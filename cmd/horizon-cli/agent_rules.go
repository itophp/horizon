package main

import (
	"fmt"

	"horizon/internal/agentrules"
)

func (p project) checkRuleInventory() error {
	counts, err := agentrules.Check(p.root, projectCommandNames(p.tasks))
	if err != nil {
		return err
	}
	fmt.Printf("Agent rules verified: %d instructions, %d skills, %d tasks, %d gates\n",
		counts.Instructions, counts.Skills, counts.Tasks, counts.Gates)
	return nil
}

func (p project) checkValidationErrors() error {
	return agentrules.CheckValidationErrors(p.root)
}
