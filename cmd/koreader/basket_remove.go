package main

import (
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type BasketRemoval struct {
	Books   []Book `json:"books"`
	Removed int    `json:"removed"`
}

// A full basket contains at most 1000 entries. Compact identities keep the
// request below 96 KiB even when every entry is an IRC SHA-256 key.
func removeManyBasket(input io.Reader) (BasketRemoval, error) {
	var req struct {
		Identities []string `json:"identities"`
	}
	var result BasketRemoval
	if err := decodeRequestLimited(input, &req, 96*1024); err != nil {
		return result, err
	}
	if len(req.Identities) < 1 || len(req.Identities) > 1000 {
		return result, fmt.Errorf("select 1-1000 basket entries")
	}
	keys := make(map[string]bool)
	ids := make(map[int]bool)
	for _, id := range req.Identities {
		source, value, ok := strings.Cut(id, ":")
		if !ok {
			return result, fmt.Errorf("invalid basket identity")
		}
		switch source {
		case "irc":
			if len(value) != 64 || value != strings.ToLower(value) {
				return result, fmt.Errorf("invalid IRC book identity")
			}
			if _, err := hex.DecodeString(value); err != nil {
				return result, fmt.Errorf("invalid IRC book identity")
			}
			keys[value] = true
		case "gutenberg":
			n, err := strconv.Atoi(value)
			if err != nil || n <= 0 || strconv.Itoa(n) != value {
				return result, fmt.Errorf("invalid catalogue book identity")
			}
			ids[n] = true
		default:
			return result, fmt.Errorf("unknown basket source")
		}
	}
	books, err := readBasket()
	if err != nil {
		return result, err
	}
	result.Books = make([]Book, 0, len(books))
	for _, b := range books {
		remove := (b.Source == "irc" && keys[b.Key]) || (b.Source == "gutenberg" && ids[b.ID])
		if remove {
			result.Removed++
		} else {
			result.Books = append(result.Books, b)
		}
	}
	// Same atomic write as existing basket operations. Do not overwrite on
	// invalid input, errors, or if no selected identities are present.
	if result.Removed > 0 {
		if err := saveBasket(result.Books); err != nil {
			return BasketRemoval{}, err
		}
	}
	return result, nil
}
