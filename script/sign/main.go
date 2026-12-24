// Signs the checksum list of a release with the key kept on the maintainer's Mac.
//
//	go run ./script/sign -new                       creates .tooling/update-signing.key
//	go run ./script/sign v1.2.3 dist/SHA256SUMS.txt writes dist/SHA256SUMS.txt.sig
package main

import (
	"clipbridge/core"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"strings"
)

const keyPath = ".tooling/update-signing.key"

func main() {
	log.SetFlags(0)
	if len(os.Args) == 2 && os.Args[1] == "-new" {
		public, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			log.Fatal(err)
		}
		// O_EXCL: replacing the key would lock out every installed app.
		f, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			log.Fatal(err)
		}
		if _, err = f.WriteString(base64.StdEncoding.EncodeToString(private.Seed()) + "\n"); err == nil {
			err = f.Close()
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(base64.StdEncoding.EncodeToString(public))
		return
	}
	if len(os.Args) != 3 {
		log.Fatal("usage: go run ./script/sign -new | <tag> <SHA256SUMS.txt>")
	}
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		log.Fatal(err)
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		log.Fatal(keyPath + " is damaged")
	}
	sums, err := os.ReadFile(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(ed25519.NewKeyFromSeed(seed), core.UpdateMessage(os.Args[1], sums)))
	if !core.VerifyUpdate(core.UpdateKey, os.Args[1], sums, []byte(signature)) {
		log.Fatal("the key does not match UpdateKey in core/update.go")
	}
	if err := os.WriteFile(os.Args[2]+".sig", []byte(signature+"\n"), 0644); err != nil {
		log.Fatal(err)
	}
}
