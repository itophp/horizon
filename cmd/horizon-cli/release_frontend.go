package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

func buildReleaseFrontends(root, output string) error {
	apps, err := os.ReadDir(filepath.Join(root, "apps"))
	if err != nil {
		return err
	}
	type appBuild struct {
		name       string
		viteOutDir bool
	}
	var projects []appBuild
	for _, app := range apps {
		if !app.IsDir() {
			continue
		}
		manifest := filepath.Join(root, "apps", app.Name(), "package.json")
		raw, err := os.ReadFile(manifest)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var pkg struct {
			Scripts struct {
				Build string `json:"build"`
			} `json:"scripts"`
		}
		if err := json.Unmarshal(raw, &pkg); err != nil {
			return fmt.Errorf("%s: %w", manifest, err)
		}
		if strings.TrimSpace(pkg.Scripts.Build) != "" {
			fields := strings.Fields(pkg.Scripts.Build)
			vite := len(fields) >= 2 && fields[len(fields)-2] == "vite" && fields[len(fields)-1] == "build"
			projects = append(projects, appBuild{app.Name(), vite})
		}
	}
	if len(projects) == 0 {
		return fmt.Errorf("no frontend projects with a build script in apps/")
	}

	frontend := project{root: root, env: &localEnvironment{}}
	tool, packageManager, err := releasePnpm(root)
	if err != nil {
		return err
	}
	versionCheck := frontend.command("", tool[0], append(slices.Clone(tool[1:]), "--version")...)
	versionCheck.Stdout = nil
	version, err := versionCheck.Output()
	if err != nil {
		return fmt.Errorf("start %s: %w", packageManager, err)
	}
	if "pnpm@"+strings.TrimSpace(string(version)) != packageManager {
		return fmt.Errorf("frontend build requires %s; install the pinned version or use Corepack", packageManager)
	}
	install := []string{"install", "--frozen-lockfile", "--prod=false"}
	if store := releasePnpmStore(root, packageManager); store != "" {
		install = append(install, "--store-dir", store)
	}
	if err := runChild(frontend.command("", tool[0], append(slices.Clone(tool[1:]), install...)...)); err != nil {
		return fmt.Errorf("install frontend dependencies from pnpm-lock.yaml: %w", err)
	}
	for _, app := range projects {
		if err := buildReleaseFrontend(frontend, tool, app.name, filepath.Join(output, app.name), app.viteOutDir); err != nil {
			return fmt.Errorf("frontend %s: %w", app.name, err)
		}
	}
	return nil
}

func releasePnpm(root string) ([]string, string, error) {
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nil, "", err
	}
	var manifest struct {
		PackageManager string `json:"packageManager"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, "", fmt.Errorf("read package.json: %w", err)
	}
	version, pinned := strings.CutPrefix(manifest.PackageManager, "pnpm@")
	if !pinned || version == "" {
		return nil, "", fmt.Errorf("package.json must pin the pnpm version")
	}
	version, _, hasIntegrity := strings.Cut(version, "+")
	local := filepath.Join(root, ".tools", "pnpm")
	tool := filepath.Join(local, "bin", "pnpm.cjs")
	if info, err := os.Stat(tool); !hasIntegrity && err == nil && info.Mode().IsRegular() {
		if raw, err := os.ReadFile(filepath.Join(local, "package.json")); err == nil {
			var installed struct{ Name, Version string }
			if json.Unmarshal(raw, &installed) == nil && installed.Name == "pnpm" && installed.Version == version {
				return []string{"node", tool}, "pnpm@" + version, nil
			}
		}
	}
	if corepack, err := exec.LookPath("corepack"); err == nil {
		return []string{corepack, "pnpm"}, "pnpm@" + version, nil
	}
	pnpm, err := exec.LookPath("pnpm")
	if err != nil {
		return nil, "", fmt.Errorf("install pnpm %s or Corepack", version)
	}
	return []string{pnpm}, "pnpm@" + version, nil
}

func releasePnpmStore(root, packageManager string) string {
	if os.Getenv("npm_config_store_dir") != "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(root, "node_modules", ".modules.yaml"))
	if err != nil {
		return ""
	}
	var metadata struct {
		PackageManager string `yaml:"packageManager"`
		StoreDir       string `yaml:"storeDir"`
	}
	if yaml.Unmarshal(raw, &metadata) != nil || metadata.PackageManager != packageManager || !filepath.IsAbs(metadata.StoreDir) {
		return ""
	}
	if info, err := os.Stat(metadata.StoreDir); err == nil && info.IsDir() {
		return metadata.StoreDir
	}
	return ""
}

func buildReleaseFrontend(frontend project, tool []string, name, output string, viteOutDir bool) (err error) {
	app := filepath.Join("apps", name)
	build := append(slices.Clone(tool[1:]), "run", "build")
	fmt.Printf("Building frontend %s\n", name)
	if viteOutDir {
		if err := runChild(frontend.command(app, tool[0], append(build, "--outDir", output)...)); err != nil {
			return err
		}
		return checkFrontendOutput(output)
	}
	appDir := filepath.Join(frontend.root, app)
	dist := filepath.Join(appDir, "dist")
	info, err := os.Lstat(dist)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && !info.IsDir() {
		return fmt.Errorf("%s is not a regular build output directory", dist)
	}

	// Keep the project's previous output while requiring the build to create a fresh dist.
	var backupDir string
	if info != nil {
		backupDir, err = os.MkdirTemp(appDir, ".horizon-dist-")
		if err != nil {
			return err
		}
		if err = os.Rename(dist, filepath.Join(backupDir, "dist")); err != nil {
			return errors.Join(err, os.Remove(backupDir))
		}
	}
	defer func() {
		if cleanupErr := os.RemoveAll(dist); cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
			return
		}
		if backupDir != "" {
			if restoreErr := os.Rename(filepath.Join(backupDir, "dist"), dist); restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("restore previous build output from %s: %w", backupDir, restoreErr))
				return
			}
			err = errors.Join(err, os.Remove(backupDir))
		}
	}()

	if err := runChild(frontend.command(app, tool[0], build...)); err != nil {
		return err
	}
	if err := checkFrontendOutput(dist); err != nil {
		return err
	}
	return os.CopyFS(output, os.DirFS(dist))
}

func checkFrontendOutput(path string) error {
	fresh, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("build did not produce %s: %w", path, err)
	}
	if !fresh.IsDir() {
		return fmt.Errorf("build output %s is not a regular directory", path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("build output %s is empty", path)
	}
	return nil
}
