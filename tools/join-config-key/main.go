// join-config-key prints the public key for a persisted rf4ss join-config
// signing key. It is used by package-join.ps1 to embed client trust material.
package main

import (
	"crypto/ed25519"
	"flag"
	"fmt"
	"os"

	"github.com/OpenFisherCommunity/OFCL/internal/joinconfig"
)

func main() {
	keyPath := flag.String("key", "certs/join-config.key", "Ed25519 PKCS#8 key path")
	flag.Parse()
	privateKey, err := joinconfig.EnsurePrivateKey(*keyPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(joinconfig.EncodePublicKey(privateKey.Public().(ed25519.PublicKey)))
}
