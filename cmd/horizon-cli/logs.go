package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const archivedLogName = "20060102T150405.000000000Z.log"

// The service lock serializes rotations. The child keeps writing to the fixed
// path after the CLI exits, so a terminal or a follower can detach at any time.
func openServiceLog(dir, name string) (*os.File, error) {
	path := filepath.Join(dir, name+".log")
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular log file", path)
		}
		archive := filepath.Join(dir, "logs", name)
		if err := os.MkdirAll(archive, 0700); err != nil {
			return nil, err
		}
		dest := filepath.Join(archive, time.Now().UTC().Format(archivedLogName))
		if _, err := os.Lstat(dest); err == nil {
			return nil, fmt.Errorf("log archive already exists: %s", dest)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := os.Rename(path, dest); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0600)
}

func previousLog(dir, name string) (string, error) {
	archive := filepath.Join(dir, "logs", name)
	entries, err := os.ReadDir(archive)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if _, err := time.Parse(archivedLogName, entry.Name()); err == nil && entry.Type().IsRegular() {
			return filepath.Join(archive, entry.Name()), nil
		}
	}
	return "", fmt.Errorf("%s: no previous log in %s: %w", name, archive, os.ErrNotExist)
}

func logsCommand(ctx context.Context, args []string, out output) error {
	var targets []string
	var follow, previous bool
	tail := 100
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "-f" || arg == "--follow":
			follow = true
		case arg == "--previous":
			previous = true
		case arg == "--tail" || strings.HasPrefix(arg, "--tail="):
			value := strings.TrimPrefix(arg, "--tail=")
			if arg == "--tail" && i+1 < len(args) {
				i++
				value = args[i]
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return fmt.Errorf("--tail requires a non-negative line count")
			}
			tail = n
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown logs option %q", arg)
		default:
			targets = append(targets, arg)
		}
	}
	if previous && follow {
		return fmt.Errorf("--previous selects an archived log and cannot be followed")
	}
	selected, err := selectServices(targets)
	if err != nil {
		return err
	}
	root, err := repositoryRoot()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, ".local", "horizon-cli")
	var logs []logCursor
	var missing []error
	for _, name := range selected {
		path := filepath.Join(dir, name+".log")
		if previous {
			path, err = previousLog(dir, name)
		} else if !follow {
			_, err = os.Stat(path)
		}
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, err)
			continue
		}
		if err != nil {
			return err
		}
		logs = append(logs, logCursor{name: name, path: path, tail: tail})
	}
	if len(logs) == 0 {
		return errors.Join(missing...)
	}
	if len(missing) > 0 && !out.quiet {
		fmt.Fprintln(out.stderr, errors.Join(missing...))
	}
	if follow {
		out.progress("Following %s logs · Ctrl+C stops following", strings.Join(selected, ", "))
	}
	return readLogs(ctx, logs, follow, out)
}

func recentLog(path, name string, n int) (string, error) {
	var lines strings.Builder
	log := logCursor{path: path, name: name, tail: n}
	err := log.read(output{stdout: &lines}, false)
	return strings.TrimSuffix(lines.String(), "\n"), err
}

func followStartup(ctx context.Context, path, name string, out output) error {
	stream := output{stdout: out.stderr}
	return readLogs(ctx, []logCursor{{path: path, name: name, tail: -1}}, true, stream)
}

func readLogs(ctx context.Context, logs []logCursor, follow bool, out output) error {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	drain := !follow
	for {
		for i := range logs {
			err := logs[i].read(out, !drain)
			if follow && errors.Is(err, os.ErrNotExist) {
				// A restart can briefly leave no current log between rename and open.
				logs[i].tail = -1
				continue
			}
			if err != nil {
				return err
			}
		}
		if drain {
			return nil
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			drain = true // Flush the last writes, including a final line without a newline.
		}
	}
}

type logCursor struct {
	path, name  string
	tail        int
	file        os.FileInfo
	offset      int64
	skipPartial bool
}

// Reopen by name so a follower switches runs without holding a lock or
// keeping an old file open. Never assemble a partial line across runs.
func (l *logCursor) read(out output, follow bool) error {
	// OpenInRoot also permits renaming the file while it is read on Windows.
	f, err := os.OpenInRoot(filepath.Dir(l.path), filepath.Base(l.path))
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	switch {
	case l.file == nil:
		l.offset, err = tailOffset(f, info.Size(), l.tail)
		if err != nil {
			return err
		}
		// A credential label may precede the offset chosen by --tail 0.
		// Never publish the suffix of that existing line by itself.
		if follow && l.tail == 0 && l.offset > 0 {
			var last [1]byte
			if _, err := f.ReadAt(last[:], l.offset-1); err != nil {
				return err
			}
			l.skipPartial = last[0] != '\n'
		}
	case !os.SameFile(l.file, info) || info.Size() < l.offset:
		l.offset = 0
		l.skipPartial = false
	}
	l.file = info
	if l.offset == info.Size() {
		return nil
	}
	reader := bufio.NewReader(io.NewSectionReader(f, l.offset, info.Size()-l.offset))
	for {
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		if err == io.EOF && (follow || line == "") {
			return nil
		}
		if l.skipPartial {
			l.skipPartial = err == io.EOF
		} else if err := writeLogLine(out, l.name, strings.TrimRight(line, "\r\n")); err != nil {
			return err
		}
		l.offset += int64(len(line))
	}
}

// Look backwards in blocks. Even a very large service log only needs a read
// of its suffix for ordinary --tail and startup error reports.
func tailOffset(f *os.File, size int64, n int) (int64, error) {
	if n == 0 {
		return size, nil
	}
	if n < 0 {
		return 0, nil
	}
	var buf [8192]byte
	for end := size; end > 0; {
		start := max(0, end-int64(len(buf)))
		block := buf[:end-start]
		if _, err := f.ReadAt(block, start); err != nil {
			return 0, err
		}
		for i := len(block) - 1; i >= 0; i-- {
			if block[i] == '\n' && start+int64(i) != size-1 {
				n--
				if n == 0 {
					return start + int64(i) + 1, nil
				}
			}
		}
		end = start
	}
	return 0, nil
}
