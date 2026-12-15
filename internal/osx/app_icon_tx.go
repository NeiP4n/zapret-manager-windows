package osx

import (
	"errors"
	"fmt"
)

// applyAppIconChoice is the platform-neutral transaction seam. The shortcut
// adapter must preserve all other shortcut properties and roll back a partial
// update on failure. If settings persistence fails, restore the previous
// selection's icon before returning an error.
func applyAppIconChoice(previous, next string, prepare func(string) (string, error), update func(string) error, persist func(string) error) error {
	oldLocation, err := prepare(previous)
	if err != nil {
		return err
	}
	location, err := prepare(next)
	if err != nil {
		return err
	}
	if err := update(location); err != nil {
		return err
	}
	if err := persist(next); err != nil {
		if rollbackErr := update(oldLocation); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("не удалось вернуть значок ярлыка: %w", rollbackErr))
		}
		return err
	}
	return nil
}
