package plugin

import (
	"bytes"
	"context"
	"os/exec"
	"testing"
	"time"
)

// Exercise the embedded boundary with transport spies: HTTP/2 sensitivity
// metadata and Request ownership are not observable in a server's headers.
func TestPluginVendorHeaderSemantics(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "-e", vendorHeadersJS)
	cmd.Stdin = bytes.NewReader(hostJS)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const vendorHeadersJS = `
const assert = require("node:assert/strict")
const vm = require("node:vm")
const source = require("node:fs").readFileSync(0, "utf8")
const start = source.indexOf("function hostMarked(")
const end = source.indexOf("// signInSignal", start)
assert.ok(start >= 0 && end > start)
class ClientRequest { _storeHeader() {} }
class ClientHttp2Session { request(h, opts) { return { h, opts } } }
const c = vm.createContext({ Request, Headers, URL, process: { env: {} },
  http: { ClientRequest }, http2: { ClientHttp2Session } })
vm.runInContext(source.slice(start, end), c)
const run = code => vm.runInContext(code, c)
const sensitive = Symbol("sensitiveHeaders")
const headers = { ":path": "/models/magpie/infer", ":authority": "hapi.internal",
  "content-type": "multipart/form-data; boundary=magpie-123",
  "authorization": "Bearer secret", "x-private": "opaque", "x-hapi-trace": "yes",
  [sensitive]: ["authorization", "x-private"] }
const opts = { endStream: true }
const sent = new ClientHttp2Session().request(headers, opts)
assert.equal(sent.h[":path"], headers[":path"], "keep routing pseudoheaders")
assert.equal(sent.h["content-type"], headers["content-type"], "keep upload framing")
assert.equal(sent.h[sensitive], headers[sensitive], "keep never-index metadata")
assert.equal(sent.h["x-hapi-trace"], undefined)
assert.equal(headers["x-hapi-trace"], "yes", "do not mutate caller's headers")
assert.equal(sent.opts, opts)
c.clean = new Request("http://localhost/upload", { method: "POST", body: "body" })
assert.equal(run("unsaid(clean)[0]"), c.clean, "clean requests retain body ownership")
c.dirty = new Request("http://localhost/upload", { method: "POST", body: "body", headers: { "x-hapi": "yes" } })
c.override = { headers: { "content-type": "text/plain" } }
const overridden = run("unsaid(dirty, override)")
assert.equal(overridden[0], c.dirty, "init headers replace Request headers without cloning its body")
assert.equal(overridden[1], c.override)
`
