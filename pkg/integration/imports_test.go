package integration_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestNoWebRTC checks that only the calls' packages compile the WebRTC
// library: the SDK, its fake server and a bot that takes no part in calls
// do without.
func TestNoWebRTC(t *testing.T) {
	const module = "busypeople.tech/server/pkg/integration"
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps",
		module, module+"/integrationtest", module+"/examples/hello").CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "github.com/pion/") {
		t.Errorf("the WebRTC library is compiled:\n%s", out)
	}
}
