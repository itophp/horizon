package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func runWithConfig(root string, args []string) error {
	env, err := loadEnvironment(root)
	if err != nil {
		return err
	}
	return runChild(project{root: root, env: env}.command("", args[0], args[1:]...))
}

func (p project) devFrontend(args []string) error {
	name := "web"
	if len(args) > 1 {
		return fmt.Errorf("usage: horizon-cli dev [frontend-directory]")
	}
	if len(args) == 1 {
		name = args[0]
	}
	if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
		return fmt.Errorf("expected a frontend directory under apps/")
	}
	commands, checks := p.env.inspect(p.root, []string{"frontend"}, name)
	if err := requiredChecks(checks); err != nil {
		return err
	}
	cmd := commands["frontend"]
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return runChild(cmd)
}
