package scaffold

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
)

func isMissing(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// Apply re-renders in a root confined to this checkout. An atomic no-replace
// rename is needed even for an empty target directory created after planning.
func Apply(root *os.Root, p Plan, c Catalog) (changed bool, err error) {
	if p.Spec.Mode != "new-module" {
		return false, fmt.Errorf("existing modules are patch-only")
	}
	trusted, files, err := prepare(p.Spec, c, root.FS())
	if err != nil {
		return false, err
	}
	if !reflect.DeepEqual(trusted, p) {
		return false, fmt.Errorf("stale or altered plan: review a new plan")
	}
	parent, err := root.OpenRoot("applications")
	if err != nil {
		return false, err
	}
	defer parent.Close()
	target := p.Spec.Module
	info, err := parent.Lstat(target)
	if err == nil {
		if !info.IsDir() {
			return false, fmt.Errorf("unsafe destination %s", target)
		}
		existing, err := parent.OpenRoot(target)
		if err != nil {
			return false, err
		}
		defer existing.Close()
		return false, matchFiles(existing, files)
	}
	if !isMissing(err) {
		return false, err
	}
	stage := ".scaffold-" + rand.Text()
	if err = parent.Mkdir(stage, 0700); err != nil {
		return false, err
	}
	work, err := parent.OpenRoot(stage)
	if err != nil {
		return false, err
	}
	defer work.Close()
	if err = sameDirectory(parent, stage, work); err != nil {
		return false, err
	}
	created := map[string]fs.FileInfo{}
	defer func() {
		if !changed {
			err = errors.Join(err, removeStaged(parent, stage, work, created))
		}
	}()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file, err := work.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return false, err
		}
		_, err = file.Write(files[name])
		info, statErr := file.Stat()
		if statErr == nil {
			created[name] = info
		}
		if err = errors.Join(err, statErr, file.Close()); err != nil {
			return false, err
		}
	}
	inv, err := scan(root.FS(), p.Spec, c)
	if err != nil {
		return false, err
	}
	if digest, err := treeDigest(inv); err != nil || digest != trusted.TreeDigest {
		return false, fmt.Errorf("workspace changed while staging")
	}
	dir, err := parent.Open(".")
	if err != nil {
		return false, err
	}
	defer dir.Close()
	if err = matchFiles(work, files); err != nil {
		return false, err
	}
	if err = sameDirectory(root, "applications", parent); err != nil {
		return false, err
	}
	if err = sameDirectory(parent, stage, work); err != nil {
		return false, err
	}
	if err = renameExclusive(dir, stage, target); err != nil {
		return false, fmt.Errorf("cannot commit %s: %w", target, err)
	}
	return true, nil
}

func sameDirectory(parent *os.Root, name string, opened *os.Root) error {
	expected, err := opened.Stat(".")
	if err != nil {
		return err
	}
	current, err := parent.Lstat(name)
	if err != nil || !current.IsDir() || !os.SameFile(current, expected) {
		return fmt.Errorf("%s changed during apply", name)
	}
	return nil
}

// A failed apply may coincide with an editor moving or changing the staging
// directory. Work relative to the open directory and preserve replacements.
func removeStaged(parent *os.Root, name string, work *os.Root, created map[string]fs.FileInfo) error {
	if err := sameDirectory(parent, name, work); err != nil {
		return err
	}
	var failures error
	for file, before := range created {
		after, err := work.Lstat(file)
		if isMissing(err) {
			continue
		}
		if err != nil {
			failures = errors.Join(failures, err)
		} else if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			failures = errors.Join(failures, fmt.Errorf("preserved changed file %s/%s", name, file))
		} else {
			failures = errors.Join(failures, work.Remove(file))
		}
	}
	if failures != nil {
		return failures
	}
	if err := sameDirectory(parent, name, work); err != nil {
		return err
	}
	return parent.Remove(name)
}

func matchFiles(root *os.Root, files map[string][]byte) error {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if len(entries) != len(files) {
		return fmt.Errorf("target exists with different contents")
	}
	for _, entry := range entries {
		want, ok := files[entry.Name()]
		if !ok || !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected target file %s", entry.Name())
		}
		raw, err := root.ReadFile(entry.Name())
		if err != nil {
			return err
		}
		if !bytes.Equal(raw, want) {
			return fmt.Errorf("modified target file %s", entry.Name())
		}
	}
	return nil
}
