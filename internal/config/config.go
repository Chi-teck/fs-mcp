// Package config reads fs-mcp's settings from its FS_MCP_* environment variables and validates them.
package config

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Config is a validated configuration. It holds the API key and the Basic auth password: never log or print it.
type Config struct {
	// URL is the FreeScout base URL as given, without surrounding whitespace and trailing slashes:
	// http or https, a host, and a path when FreeScout is installed in a subfolder. No credentials,
	// query or fragment.
	URL    string
	APIKey string
	// BasicAuthUser and BasicAuthPassword are both set, or both empty when Basic auth is off.
	BasicAuthUser     string
	BasicAuthPassword string
	// AttachmentDir and DownloadDir are absolute paths with symlinks resolved, or empty when the folder is off.
	AttachmentDir string
	DownloadDir   string
}

const (
	attachmentDirVar = "FS_MCP_ATTACHMENT_DIR"
	downloadDirVar   = "FS_MCP_DOWNLOAD_DIR"
)

// Load reads the FS_MCP_* variables through getenv and validates them. main passes os.Getenv; tests pass their own
// function, so the variables of the shell running them never matter. An empty variable counts as unset.
// The error names every problem on one line, joined with "; ". No message repeats the API key, the Basic auth
// password or the URL's credentials.
func Load(getenv func(string) string) (Config, error) {
	var c Config
	var problems []string
	c.URL, problems = checkURL(getenv("FS_MCP_URL"))

	c.APIKey = getenv("FS_MCP_API_KEY")
	switch {
	case c.APIKey == "":
		problems = append(problems, "FS_MCP_API_KEY is not set")
	case strings.ContainsFunc(c.APIKey, unicode.IsSpace):
		problems = append(problems, "FS_MCP_API_KEY must not contain whitespace")
	}

	c.BasicAuthUser = getenv("FS_MCP_BASIC_AUTH_USER")
	c.BasicAuthPassword = getenv("FS_MCP_BASIC_AUTH_PASSWORD")
	switch {
	case c.BasicAuthUser != "" && c.BasicAuthPassword == "":
		problems = append(problems, "FS_MCP_BASIC_AUTH_USER is set but FS_MCP_BASIC_AUTH_PASSWORD is not: set both or neither")
	case c.BasicAuthUser == "" && c.BasicAuthPassword != "":
		problems = append(problems, "FS_MCP_BASIC_AUTH_PASSWORD is set but FS_MCP_BASIC_AUTH_USER is not: set both or neither")
	}

	home := homeDir()
	var problem string
	c.AttachmentDir, problem = checkFolder(attachmentDirVar, getenv(attachmentDirVar), home)
	if problem != "" {
		problems = append(problems, problem)
	}
	c.DownloadDir, problem = checkFolder(downloadDirVar, getenv(downloadDirVar), home)
	if problem != "" {
		problems = append(problems, problem)
	}

	// Overlapping folders would let a saved customer document be attached to a reply to someone else.
	if a, d := c.AttachmentDir, c.DownloadDir; a != "" && d != "" {
		switch {
		case a == d:
			problems = append(problems, "FS_MCP_ATTACHMENT_DIR and FS_MCP_DOWNLOAD_DIR must be different folders")
		case strings.HasPrefix(d, a+string(filepath.Separator)):
			problems = append(problems, "FS_MCP_DOWNLOAD_DIR must not be inside FS_MCP_ATTACHMENT_DIR")
		case strings.HasPrefix(a, d+string(filepath.Separator)):
			problems = append(problems, "FS_MCP_ATTACHMENT_DIR must not be inside FS_MCP_DOWNLOAD_DIR")
		}
	}

	if len(problems) > 0 {
		return Config{}, errors.New(strings.Join(problems, "; "))
	}
	return c, nil
}

// checkURL returns the base URL, trimmed as Config.URL says, and the problems with it.
func checkURL(raw string) (string, []string) {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	if s == "" {
		return "", []string{"FS_MCP_URL is not set"}
	}
	u, err := url.Parse(s)
	if err != nil {
		// url.Parse's error quotes the whole input, and its inner error can quote part of it, such as a piece of
		// a password: give no details.
		return "", []string{"FS_MCP_URL is not a valid URL"}
	}
	var problems []string
	if u.Scheme != "http" && u.Scheme != "https" { // url.Parse lowercases the scheme
		problems = append(problems, "FS_MCP_URL must start with http:// or https://")
	} else if u.Hostname() == "" { // Hostname, not Host: "https://:8080" has a Host but no host name
		problems = append(problems, "FS_MCP_URL must include a host name")
	}
	if u.User != nil { // also "https://@host"
		problems = append(problems, "FS_MCP_URL must not include credentials (user:password@): remove them and set FS_MCP_BASIC_AUTH_USER and FS_MCP_BASIC_AUTH_PASSWORD instead")
	}
	if u.RawQuery != "" || u.ForceQuery { // ForceQuery: a bare "?"
		problems = append(problems, "FS_MCP_URL must not include a query (?...): remove it")
	}
	if strings.Contains(s, "#") { // url.Parse drops an empty fragment, so check the string
		problems = append(problems, "FS_MCP_URL must not include a fragment (#...): remove it")
	}
	if strings.HasSuffix(u.Path, "/api") {
		problems = append(problems, "FS_MCP_URL must not end with /api: remove it")
	}
	return s, problems
}

// checkFolder returns the folder with symlinks resolved, or a problem. An unset folder gives neither.
func checkFolder(name, value, home string) (string, string) {
	if value == "" {
		return "", ""
	}
	if !filepath.IsAbs(value) {
		return "", name + " must be an absolute path"
	}
	dir, err := filepath.EvalSymlinks(value)
	if err != nil {
		return "", name + " must be an existing folder: " + err.Error()
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", name + " must be a folder, not a file"
	}
	if dir == "/" {
		return "", name + " must not be the root folder"
	}
	if home != "" && dir == home {
		return "", name + " must not be your home folder"
	}
	return dir, ""
}

// homeDir returns the user's home folder with symlinks resolved, or "" when it is unknown or missing,
// in which case the home rule is skipped.
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return ""
	}
	return home
}
