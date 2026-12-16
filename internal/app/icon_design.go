package app

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"unicode/utf8"
)

// IconDesign preserves the editable source of a generated application icon.
type IconDesign struct {
	Background []string `json:"background"`
	Ink        []string `json:"ink"`
	Letter     string   `json:"letter"`
}

var iconColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (d IconDesign) Valid() bool {
	if !utf8.ValidString(d.Letter) || utf8.RuneCountInString(d.Letter) < 1 || utf8.RuneCountInString(d.Letter) > 2 {
		return false
	}
	for _, colors := range [][]string{d.Background, d.Ink} {
		if len(colors) < 1 || len(colors) > 5 {
			return false
		}
		for _, color := range colors {
			if !iconColor.MatchString(color) {
				return false
			}
		}
	}
	return true
}

func SaveIconDesign(id string, design IconDesign) error {
	if !customIconPattern.MatchString(id) || !design.Valid() {
		return fmt.Errorf("некорректный дизайн значка")
	}
	data, err := json.Marshal(design)
	if err != nil {
		return err
	}
	return WriteAppearanceFile(P("icons", id+".json"), data)
}

func ReadIconDesign(id string) *IconDesign {
	if !customIconPattern.MatchString(id) {
		return nil
	}
	data, err := os.ReadFile(P("icons", id+".json"))
	if err != nil {
		return nil
	}
	var design IconDesign
	if json.Unmarshal(data, &design) != nil || !design.Valid() {
		return nil
	}
	return &design
}
