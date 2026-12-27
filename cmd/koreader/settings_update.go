package main

import (
	"encoding/json"
	"fmt"
	"io"
)

func updateSettings(input io.Reader) (Settings, error) {
	current, err := loadSettings()
	if err != nil {
		return current, err
	}

	decoder := json.NewDecoder(
		io.LimitReader(input, 16384),
	)

	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&current); err != nil {
		return current, fmt.Errorf(
			"invalid settings: %w", err,
		)
	}

	var extra any

	if err := decoder.Decode(&extra); err != io.EOF {
		return current, fmt.Errorf(
			"unexpected additional input",
		)
	}

	if err := validateSettings(current); err != nil {
		return current, err
	}

	if err := saveSettings(current); err != nil {
		return current, err
	}

	return current, nil
}
