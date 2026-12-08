package plugin

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestBunHTTPHooksRejectIncompatibleRuntime(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	script := `
const assert = require("node:assert/strict")
const vm = require("node:vm")
const code = require("node:fs").readFileSync(0, "utf8")
const ok = () => ({ ClientRequest: { prototype: { _storeHeader() {} } },
  ClientHttp2Session: { prototype: { request() {} } } })
vm.runInNewContext(code, { require: ok })
assert.throws(() => vm.runInNewContext(code, { require: () => ({}) }), /Missing HTTP header hook/)
const frozen = ok()
Object.freeze(frozen.ClientHttp2Session.prototype)
assert.throws(() => vm.runInNewContext(code, { require: () => frozen }), /HTTP header hook is not writable/)
`
	cmd := exec.CommandContext(ctx, node, "-e", script)
	cmd.Stdin = strings.NewReader(bunHTTPCheck)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
