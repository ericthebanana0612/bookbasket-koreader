package main

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// History is useful for the actual catalogue title (including an edition name).
// Only successful records with a full matching path are considered.
func filenameHistory() map[string]Book {
	result := map[string]Book{}
	history, err := readHistory()
	if err != nil {
		return result
	}
	for _, entry := range history {
		if entry.Status != "success" || entry.Path == "" ||
			strings.TrimSpace(entry.Title) == "" || strings.TrimSpace(entry.Author) == "" {
			continue
		}
		result[filepath.Clean(entry.Path)] = Book{Title: entry.Title, Author: entry.Author}
	}
	return result
}

const metadataLimit = 2 * 1024 * 1024

func readEPUBMetadataFile(z *zip.ReadCloser, name string) ([]byte, bool) {
	// Metadata is read from the ZIP only. Nothing is extracted to disk.
	if name == "" || path.IsAbs(name) || path.Clean(name) != name || strings.HasPrefix(name, "../") ||
		strings.ContainsAny(name, "\\\x00") {
		return nil, false
	}
	for _, f := range z.File {
		if f.Name != name {
			continue
		}
		if f.FileInfo().IsDir() || f.UncompressedSize64 > metadataLimit {
			return nil, false
		}
		r, err := f.Open()
		if err != nil {
			return nil, false
		}
		data, err := io.ReadAll(io.LimitReader(r, metadataLimit+1))
		closeErr := r.Close()
		return data, err == nil && closeErr == nil && len(data) <= metadataLimit
	}
	return nil, false
}

func epubFilenameMetadata(filename string) (Book, bool) {
	z, err := zip.OpenReader(filename)
	if err != nil {
		return Book{}, false
	}
	defer z.Close()
	if len(z.File) > 10000 {
		return Book{}, false
	}
	raw, ok := readEPUBMetadataFile(z, "META-INF/container.xml")
	if !ok {
		return Book{}, false
	}
	var container struct {
		Rootfiles []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if xml.Unmarshal(raw, &container) != nil || len(container.Rootfiles) == 0 {
		return Book{}, false
	}
	raw, ok = readEPUBMetadataFile(z, container.Rootfiles[0].Path)
	if !ok {
		return Book{}, false
	}
	var pkg struct {
		Metadata struct {
			Titles   []string `xml:"http://purl.org/dc/elements/1.1/ title"`
			Creators []struct {
				Name string `xml:",chardata"`
				ID   string `xml:"id,attr"`
				Role string `xml:"role,attr"`
			} `xml:"http://purl.org/dc/elements/1.1/ creator"`
			Meta []struct {
				Refines  string `xml:"refines,attr"`
				Property string `xml:"property,attr"`
				Value    string `xml:",chardata"`
			} `xml:"meta"`
		} `xml:"metadata"`
	}
	if xml.Unmarshal(raw, &pkg) != nil {
		return Book{}, false
	}
	title := ""
	for _, t := range pkg.Metadata.Titles {
		if t = strings.TrimSpace(t); t != "" {
			title = t
			break
		}
	}
	roles := map[string]string{}
	for _, m := range pkg.Metadata.Meta {
		if m.Property == "role" && strings.HasPrefix(m.Refines, "#") {
			roles[strings.TrimPrefix(m.Refines, "#")] = strings.TrimSpace(m.Value)
		}
	}
	authors := []string{}
	seen := map[string]bool{}
	for _, c := range pkg.Metadata.Creators {
		role := strings.ToLower(strings.TrimSpace(c.Role))
		if role == "" && c.ID != "" {
			role = strings.ToLower(roles[c.ID])
		}
		if role != "" && role != "aut" && role != "author" && !strings.HasSuffix(role, "/aut") {
			continue
		}
		name := strings.TrimSpace(c.Name)
		if name != "" && !seen[name] {
			authors = append(authors, name)
			seen[name] = true
		}
	}
	if title == "" || len(authors) == 0 {
		return Book{}, false
	}
	return Book{Title: title, Author: strings.Join(authors, ", ")}, true
}

var filenameCopyNumber = regexp.MustCompile(` \(([2-9]|[1-9][0-9]+)\)$`)

// Use explicit metadata, not a guessed split on " - ". When metadata is
// unavailable, preserve the existing order and only remove known clutter.
func suggestBookFilename(filename string, history map[string]Book) string {
	name := filepath.Base(filename)
	fallback := cleanBookFilename(name)
	if !strings.EqualFold(filepath.Ext(name), ".epub") {
		return fallback
	}
	book, ok := history[filepath.Clean(filename)]
	if !ok {
		book, ok = epubFilenameMetadata(filename)
	}
	if !ok {
		return fallback
	}
	target := filenameForBook(book)
	// Keep a generated duplicate suffix, rather than collapsing distinct copies.
	cleanedStem := strings.TrimSuffix(fallback, filepath.Ext(fallback))
	if suffix := filenameCopyNumber.FindString(cleanedStem); suffix != "" {
		base := strings.TrimSuffix(cleanedStem, suffix) + ".epub"
		if strings.EqualFold(base, target) || strings.EqualFold(base, filenameForBookOrder(book, true, false)) {
			return strings.TrimSuffix(target, ".epub") + suffix + ".epub"
		}
	}
	return target
}
