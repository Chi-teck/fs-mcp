package config

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	attVar = "FS_MCP_ATTACHMENT_DIR"
	dlVar  = "FS_MCP_DOWNLOAD_DIR"
)

// getenv returns a lookup function over vars, so no test reads the process environment.
func getenv(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

// env returns a valid environment with the given variables added or replaced; "" removes one.
func env(extra map[string]string) map[string]string {
	vars := map[string]string{
		"FS_MCP_URL":     "https://help.example.com",
		"FS_MCP_API_KEY": "test-key",
	}
	maps.Copy(vars, extra)
	return vars
}

// tempDir returns a temporary folder with symlinks resolved, as Load reports folders.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func symlink(t *testing.T, target, link string) string {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	return link
}

// loadErr loads vars and returns the error's text; it fails the test when Load succeeds.
func loadErr(t *testing.T, vars map[string]string) string {
	t.Helper()
	c, err := Load(getenv(vars))
	if err == nil {
		t.Fatalf("Load succeeded with %+v, want an error", c)
	}
	if c != (Config{}) {
		t.Errorf("Load returned %+v with an error, want the zero Config", c)
	}
	return err.Error()
}

func TestLoadValid(t *testing.T) {
	tmp := tempDir(t)
	att := mkdir(t, filepath.Join(tmp, "att"))
	att2 := mkdir(t, filepath.Join(tmp, "att2"))
	target := mkdir(t, filepath.Join(tmp, "target"))
	link := symlink(t, target, filepath.Join(tmp, "link"))

	tests := []struct {
		name string
		vars map[string]string
		want Config
	}{
		{
			"minimal",
			env(nil),
			Config{URL: "https://help.example.com", APIKey: "test-key"},
		},
		{
			"url is trimmed and keeps its port and path",
			env(map[string]string{"FS_MCP_URL": " http://127.0.0.1:8080/freescout// "}),
			Config{URL: "http://127.0.0.1:8080/freescout", APIKey: "test-key"},
		},
		{
			"basic auth",
			env(map[string]string{"FS_MCP_BASIC_AUTH_USER": "bob", "FS_MCP_BASIC_AUTH_PASSWORD": "basic-pw"}),
			Config{URL: "https://help.example.com", APIKey: "test-key", BasicAuthUser: "bob", BasicAuthPassword: "basic-pw"},
		},
		{
			"sibling folders whose names share a prefix",
			env(map[string]string{attVar: att, dlVar: att2}),
			Config{URL: "https://help.example.com", APIKey: "test-key", AttachmentDir: att, DownloadDir: att2},
		},
		{
			"sibling folders whose names share a prefix, the other way round",
			env(map[string]string{attVar: att2, dlVar: att}),
			Config{URL: "https://help.example.com", APIKey: "test-key", AttachmentDir: att2, DownloadDir: att},
		},
		{
			"a folder behind a symlink is resolved",
			env(map[string]string{attVar: link}),
			Config{URL: "https://help.example.com", APIKey: "test-key", AttachmentDir: target},
		},
		{
			"empty optional variables count as unset",
			env(map[string]string{
				"FS_MCP_BASIC_AUTH_USER": "", "FS_MCP_BASIC_AUTH_PASSWORD": "", attVar: "", dlVar: "",
			}),
			Config{URL: "https://help.example.com", APIKey: "test-key"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(getenv(tt.vars))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got != tt.want {
				t.Errorf("Load = %+v, want %+v", got, tt.want)
			}
		})
	}
}

const (
	msgNoURL         = "FS_MCP_URL is not set"
	msgBadURL        = "FS_MCP_URL is not a valid URL"
	msgScheme        = "FS_MCP_URL must start with http:// or https://"
	msgHost          = "FS_MCP_URL must include a host name"
	msgCredentials   = "FS_MCP_URL must not include credentials (user:password@): remove them and set FS_MCP_BASIC_AUTH_USER and FS_MCP_BASIC_AUTH_PASSWORD instead"
	msgQuery         = "FS_MCP_URL must not include a query (?...): remove it"
	msgFragment      = "FS_MCP_URL must not include a fragment (#...): remove it"
	msgAPISuffix     = "FS_MCP_URL must not end with /api: remove it"
	msgNoKey         = "FS_MCP_API_KEY is not set"
	msgKeySpace      = "FS_MCP_API_KEY must not contain whitespace"
	msgUserNoPass    = "FS_MCP_BASIC_AUTH_USER is set but FS_MCP_BASIC_AUTH_PASSWORD is not: set both or neither"
	msgPassNoUser    = "FS_MCP_BASIC_AUTH_PASSWORD is set but FS_MCP_BASIC_AUTH_USER is not: set both or neither"
	msgSameFolders   = "FS_MCP_ATTACHMENT_DIR and FS_MCP_DOWNLOAD_DIR must be different folders"
	msgDownloadInAtt = "FS_MCP_DOWNLOAD_DIR must not be inside FS_MCP_ATTACHMENT_DIR"
	msgAttInDownload = "FS_MCP_ATTACHMENT_DIR must not be inside FS_MCP_DOWNLOAD_DIR"
)

func TestLoadURL(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"", msgNoURL},
		{"   ", msgNoURL},
		{"/", msgNoURL},

		{"https://help example.com", msgBadURL},
		{"https://help.example.com:port", msgBadURL},

		{"help.example.com", msgScheme},
		{"ftp://help.example.com", msgScheme},

		{"https://", msgHost},
		{"https:///freescout", msgHost},
		{"https://:8080", msgHost},

		{"https://alice-user:pw-s3cret@help.example.com", msgCredentials},
		{"https://@help.example.com", msgCredentials},

		{"https://help.example.com/?page=1", msgQuery},
		{"https://help.example.com?", msgQuery},

		{"https://help.example.com/#top", msgFragment},
		{"https://help.example.com#", msgFragment},

		{"https://help.example.com/api", msgAPISuffix},
		{"https://help.example.com/api/", msgAPISuffix},
		{"https://help.example.com/support/api", msgAPISuffix},

		{
			"https://alice-user:pw-s3cret@help.example.com/api?x=1#top",
			strings.Join([]string{msgCredentials, msgQuery, msgFragment, msgAPISuffix}, "; "),
		},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			if got := loadErr(t, env(map[string]string{"FS_MCP_URL": tt.raw})); got != tt.want {
				t.Errorf("error = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadAPIKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
		want string
	}{
		{"empty", "", msgNoKey},
		{"space inside", "key-s3cret value", msgKeySpace},
		{"trailing tab", "key\t", msgKeySpace},
		{"leading newline", "\nkey", msgKeySpace},
		{"only a space", " ", msgKeySpace},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := loadErr(t, env(map[string]string{"FS_MCP_API_KEY": tt.key})); got != tt.want {
				t.Errorf("error = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadBasicAuth(t *testing.T) {
	tests := []struct {
		name string
		vars map[string]string
		want string
	}{
		{"user only", map[string]string{"FS_MCP_BASIC_AUTH_USER": "bob"}, msgUserNoPass},
		{
			"user and empty password",
			map[string]string{"FS_MCP_BASIC_AUTH_USER": "bob", "FS_MCP_BASIC_AUTH_PASSWORD": ""},
			msgUserNoPass,
		},
		{"password only", map[string]string{"FS_MCP_BASIC_AUTH_PASSWORD": "basic-pw"}, msgPassNoUser},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := loadErr(t, env(tt.vars)); got != tt.want {
				t.Errorf("error = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadFolder(t *testing.T) {
	for _, name := range []string{attVar, dlVar} {
		tmp := tempDir(t)
		home := mkdir(t, filepath.Join(tmp, "home"))
		missing := filepath.Join(tmp, "missing")
		file := filepath.Join(tmp, "file")
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}

		tests := []struct {
			name  string
			value string
			home  string // HOME for the case; empty keeps the real one
			want  string // the message after the variable's name
		}{
			{"relative", "freescout", "", " must be an absolute path"},
			{"tilde", "~/freescout", "", " must be an absolute path"},
			{"missing", missing, "", " must be an existing folder: lstat " + missing + ": no such file or directory"},
			{"file", file, "", " must be a folder, not a file"},
			{"root", "/", "", " must not be the root folder"},
			{"symlink to root", symlink(t, "/", filepath.Join(tmp, "root")), "", " must not be the root folder"},
			{"home", home, home, " must not be your home folder"},
			{"symlink to home", symlink(t, home, filepath.Join(tmp, "link")), home, " must not be your home folder"},
			{
				"home behind a symlink", home, symlink(t, home, filepath.Join(tmp, "homelink")),
				" must not be your home folder",
			},
		}
		for _, tt := range tests {
			t.Run(name+"/"+tt.name, func(t *testing.T) {
				if tt.home != "" {
					t.Setenv("HOME", tt.home)
				}
				got := loadErr(t, env(map[string]string{name: tt.value}))
				if want := name + tt.want; got != want {
					t.Errorf("error = %q, want %q", got, want)
				}
			})
		}
	}
}

func TestLoadFolderPair(t *testing.T) {
	tmp := tempDir(t)
	att := mkdir(t, filepath.Join(tmp, "att"))
	attSub := mkdir(t, filepath.Join(att, "sub"))
	dl := mkdir(t, filepath.Join(tmp, "dl"))
	dlSub := mkdir(t, filepath.Join(dl, "sub"))
	toAtt := symlink(t, att, filepath.Join(tmp, "to-att"))
	toAttSub := symlink(t, attSub, filepath.Join(tmp, "to-att-sub"))
	toDlSub := symlink(t, dlSub, filepath.Join(tmp, "to-dl-sub"))

	tests := []struct {
		name         string
		att, dl, msg string
	}{
		{"same path", att, att, msgSameFolders},
		{"download is a symlink to the attachment folder", att, toAtt, msgSameFolders},
		{"download inside attachment", att, attSub, msgDownloadInAtt},
		{"download is a symlink into the attachment folder", att, toAttSub, msgDownloadInAtt},
		{"attachment inside download", dlSub, dl, msgAttInDownload},
		{"attachment is a symlink into the download folder", toDlSub, dl, msgAttInDownload},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := loadErr(t, env(map[string]string{attVar: tt.att, dlVar: tt.dl}))
			if got != tt.msg {
				t.Errorf("error = %q, want %q", got, tt.msg)
			}
		})
	}
}

func TestLoadSeveralProblems(t *testing.T) {
	got := loadErr(t, env(map[string]string{
		"FS_MCP_URL":             "https://alice-user:pw-s3cret@help.example.com",
		"FS_MCP_API_KEY":         "key-s3cret value",
		"FS_MCP_BASIC_AUTH_USER": "bob",
		attVar:                   "relative",
	}))
	want := strings.Join([]string{msgCredentials, msgKeySpace, msgUserNoPass, attVar + " must be an absolute path"}, "; ")
	if got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestLoadHidesSecrets(t *testing.T) {
	tests := []struct {
		name string
		vars map[string]string
	}{
		{"credentials in the url", env(map[string]string{
			"FS_MCP_URL": "https://alice-user:pw-s3cret@help.example.com",
		})},
		{"url that does not parse: slash in the password", env(map[string]string{
			"FS_MCP_URL": "https://alice-user:pw-s3cret/x@help.example.com",
		})},
		{"url that does not parse: space in the password", env(map[string]string{
			"FS_MCP_URL": "https://alice-user:pw s3cret@help.example.com",
		})},
		{"key with whitespace", env(map[string]string{"FS_MCP_API_KEY": "key-s3cret value"})},
		{"password alone", env(map[string]string{"FS_MCP_BASIC_AUTH_PASSWORD": "basic-s3cret"})},
		{"all of them at once", env(map[string]string{
			"FS_MCP_URL":                 "https://alice-user:pw-s3cret@help.example.com",
			"FS_MCP_API_KEY":             "key-s3cret value",
			"FS_MCP_BASIC_AUTH_PASSWORD": "basic-s3cret",
		})},
		{"valid secrets next to another problem", env(map[string]string{
			"FS_MCP_URL":                 "ftp://help.example.com",
			"FS_MCP_API_KEY":             "key-s3cret",
			"FS_MCP_BASIC_AUTH_USER":     "alice-user",
			"FS_MCP_BASIC_AUTH_PASSWORD": "basic-s3cret",
		})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := loadErr(t, tt.vars)
			for _, secret := range []string{"alice-user", "s3cret"} {
				if strings.Contains(got, secret) {
					t.Errorf("error %q holds %q", got, secret)
				}
			}
		})
	}
}

func TestLoadIgnoresProcessEnvironment(t *testing.T) {
	t.Setenv("FS_MCP_URL", "ftp://bad")
	t.Setenv("FS_MCP_API_KEY", "a b")
	t.Setenv("FS_MCP_BASIC_AUTH_USER", "bob")
	t.Setenv(attVar, "/")
	t.Setenv(dlVar, "/")

	got, err := Load(getenv(env(nil)))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := (Config{URL: "https://help.example.com", APIKey: "test-key"}); got != want {
		t.Errorf("Load = %+v, want %+v", got, want)
	}
}
