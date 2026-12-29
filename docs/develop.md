# Develop

## Tests

Unit tests run in CI on every pull request.

TypeScript and Svelte (Vitest):

```sh
deno task test:unit
```

Go WASM bridge (needs Node, like `go_js_wasm_exec`):

```sh
GOOS=js GOARCH=wasm go test -exec "$PWD/scripts/go-js-wasm-exec" ./package/tailscale/
```

Tests of known, unfixed bugs are skipped. Run them with `-args -known-bugs`.
