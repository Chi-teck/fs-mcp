package freescout

import (
	"os"
	"testing"

	"github.com/Chi-teck/fs-mcp/internal/config"
)

// liveClient returns a client for the FreeScout test instance named by FREESCOUT_TEST_URL and
// FREESCOUT_TEST_API_KEY, and skips the test when either is unset. It never reads the server's FS_MCP_* variables.
func liveClient(t *testing.T) *Client {
	t.Helper()
	u, key := os.Getenv("FREESCOUT_TEST_URL"), os.Getenv("FREESCOUT_TEST_API_KEY")
	if u == "" || key == "" {
		t.Skip("set FREESCOUT_TEST_URL and FREESCOUT_TEST_API_KEY to run tests against a FreeScout test instance")
	}
	return New(config.Config{URL: u, APIKey: key}, "test")
}

// TestLiveMe checks the shape of users/me on the test instance; it prints nothing from it.
func TestLiveMe(t *testing.T) {
	me, err := liveClient(t).Me(t.Context())
	if err != nil {
		t.Fatal(err) // the client's sentences hold no names or addresses
	}
	if me.FirstName == "" {
		t.Error("users/me returned no first name")
	}
}
