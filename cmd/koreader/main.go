package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const (
	version         = "0.9.0-beta.1"
	protocolVersion = 1
)

type Response struct {
	Status   string `json:"status"`
	Command  string `json:"command"`
	Protocol int    `json:"protocol"`
	Data     any    `json:"data,omitempty"`
	Error    string `json:"error,omitempty"`
}

func respond(command string, data any, err error) {
	response := Response{
		Status:   "success",
		Command:  command,
		Protocol: protocolVersion,
		Data:     data,
	}

	if err != nil {
		response.Status = "error"
		response.Error = err.Error()
		response.Data = nil
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")

	if err := encoder.Encode(response); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if response.Status == "error" {
		os.Exit(1)
	}
}

func checkStorage(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, ".health-*")
	if err != nil {
		return err
	}

	defer os.Remove(f.Name())

	if _, err := f.WriteString("BookBasket health check"); err != nil {
		f.Close()
		return err
	}

	return f.Close()
}

func main() {
	if len(os.Args) != 2 {
		respond("unknown", nil,
			fmt.Errorf("expected one command"))
		return
	}

	command := os.Args[1]
	if command != "version" && command != "storage-info" {
		if err := migrateDeviceState(); err != nil {
			respond(command, nil, fmt.Errorf("could not copy legacy Kobo state: %w", err))
			return
		}
	}

	switch command {

	case "discover-status", "discover-token-set", "discover-disconnect", "discover-list", "discover-cover-cached", "discover-cover", "discover-reviews":
		data, err := discoverCommand(command, os.Stdin)
		respond(command, data, err)
	case "version":
		respond(command, map[string]any{
			"name":         "BookBasket KOReader",
			"version":      version,
			"base_version": "1.0.0",
			"go_version":   runtime.Version(),
			"architecture": runtime.GOARCH,
			"platform":     runtime.GOOS,
		}, nil)

	case "storage-info":
		respond(command, storageInfo(), nil)
	case "health":
		dir := dataDirectory()

		if err := checkStorage(dir); err != nil {
			respond(command, nil, err)
			return
		}

		s, err := loadSettings()
		if err != nil {
			respond(command, nil, err)
			return
		}
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)

		respond(command, map[string]any{
			"backend_ready":      true,
			"storage_writable":   true,
			"data_directory":     dir,
			"download_directory": s.DownloadDirectory,
			"settings_file":      filepath.Join(dir, "settings.json"),
			"cpu_count":          runtime.NumCPU(),
			"heap_alloc_bytes":   mem.Alloc,
			"runtime_sys_bytes":  mem.Sys,
			"timestamp":          time.Now().UTC().Format(time.RFC3339),
		}, nil)

	case "settings":
		settings, err := loadSettings()
		respond(command, settings, err)

	case "settings-update":
		settings, err := updateSettings(os.Stdin)
		respond(command, settings, err)

	case "search":
		result, err := searchIRC(os.Stdin)
		respond(command, result, err)
	case "irc-key-probe":
		data, err := ircKeyProbe()
		respond(command, data, err)
	case "irc-key-approve":
		data, err := ircKeyApprove(os.Stdin)
		respond(command, data, err)
	case "irc-check":
		data, err := ircCheck()
		respond(command, data, err)
	case "download":
		data, err := downloadIRC(os.Stdin)
		respond(command, data, err)
	case "history":
		data, err := readHistory()
		respond(command, data, err)
	case "basket":
		books, err := readBasket()
		respond(command, books, err)
	case "basket-add":
		books, err := addBasket(os.Stdin)
		respond(command, books, err)
	case "basket-remove-many":
		result, err := removeManyBasket(os.Stdin)
		respond(command, result, err)
	case "basket-remove":
		books, err := removeBasket(os.Stdin)
		respond(command, books, err)
	case "providers":
		d, e := providerState()
		respond(command, d, e)
	case "providers-update":
		d, e := updateProviders(os.Stdin)
		respond(command, d, e)
	case "providers-refresh":
		d, e := refreshProviders()
		respond(command, d, e)
	case "last-search":
		d, e := lastCatalogue()
		respond(command, d, e)
	case "basket-add-many":
		d, e := addManyBasket(os.Stdin)
		respond(command, d, e)
	case "rename-plan":
		d, e := renamePlan()
		respond(command, d, e)
	case "rename-apply":
		d, e := applyRenames(os.Stdin)
		respond(command, d, e)
	case "library-list":
		data, err := listManagedLibrary()
		respond(command, data, err)
	case "library-destination":
		data, err := libraryDestination(os.Stdin)
		respond(command, data, err)
	case "library-copy":
		data, err := libraryCopy(os.Stdin, false)
		respond(command, data, err)
	case "library-complete":
		data, err := libraryCopy(os.Stdin, true)
		respond(command, data, err)
	case "library-delete-record":
		data, err := recordLibraryDeletion(os.Stdin)
		respond(command, data, err)
	case "capabilities":

		respond(command, map[string]any{
			"version":            true,
			"health":             true,
			"settings":           true,
			"search":             true,
			"basket":             true,
			"downloads":          true,
			"history":            true,
			"cancellation":       true,
			"epub":               true,
			"strict_tls_default": true,
			"irc_check":          true,
			"irc_key_setup":      true,
			"irc_tls_modes":      []string{"strict", "pinned"},
			"provider_filters":   true, "cached_search": true, "filename_cleanup": true, "multi_select": true,
			"library_management": true, "verified_library_moves": true,
			"search_provider": "irc",
		}, nil)

	default:
		respond(command, nil,
			fmt.Errorf("unknown command: %s", command))
	}
}
