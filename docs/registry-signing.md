# Publishing a signed registry index

This page is for whoever operates a module registry. omnishell ships no
registry and no signing command; you sign the index with a key you control.

## Layout

A registry is a directory served over HTTPS at the URL users pin in
`config.toml`:

```text
https://modules.example.com/omnishell/
  index.toml        the index
  index.toml.sig    detached Ed25519 signature of index.toml
  <archive files>   one per module version, paths relative to the registry URL
```

## index.toml

```toml
[index]
sequence = 12                        # integer > 0, raise it on every publish
expires  = 2027-03-01T00:00:00Z      # TOML datetime; clients reject it afterwards

[[modules]]
id      = "my-module"                # must match ^[a-z][a-z0-9-]*$
version = "1.0.0"
archive = "my-module-1.0.0.tar.gz"   # relative path on the registry host
sha256  = "<64 lowercase hex characters of the archive>"
```

Unknown keys are rejected, and so is a repeated `id` + `version` pair. Clients
refuse an index whose `sequence` is lower than the last one they saw, so never
publish a lower number than before.

## Signature

`index.toml.sig` holds the standard base64 text of the raw 64-byte Ed25519
signature over the exact bytes of `index.toml` as served. Re-sign after every
change, including whitespace. Users pin the matching public key (standard
base64 of the 32 raw bytes) under `keys` in their `[registries.<name>]` table.
To rotate, publish with the new key, have users list both keys, then drop the
old one.

`openssl` cannot be used for this on macOS: the bundled LibreSSL has no raw
Ed25519 signing, and OpenSSL 3 writes PEM/DER structures rather than the raw
formats above. A small Go program does it with the standard library only:

```go
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
)

// Usage: go run sign.go keygen <private-key-file>
//        go run sign.go sign <private-key-file> <index.toml>   (prints the signature)
func main() {
	switch os.Args[1] {
	case "keygen":
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		check(err)
		check(os.WriteFile(os.Args[2], []byte(base64.StdEncoding.EncodeToString(priv.Seed())), 0o600))
		fmt.Println("public key:", base64.StdEncoding.EncodeToString(pub))
	case "sign":
		seedText, err := os.ReadFile(os.Args[2])
		check(err)
		seed, err := base64.StdEncoding.DecodeString(string(seedText))
		check(err)
		data, err := os.ReadFile(os.Args[3])
		check(err)
		fmt.Println(base64.StdEncoding.EncodeToString(ed25519.Sign(ed25519.NewKeyFromSeed(seed), data)))
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```

Keep the private key file out of the registry and out of version control.
