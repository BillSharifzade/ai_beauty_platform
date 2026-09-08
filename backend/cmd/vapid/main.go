// Command vapid prints a fresh VAPID key pair as env lines.
//
//	go run ./cmd/vapid >> .env
//
// Run once per deployment. The keys identify this server to browsers' push
// services; rotating them silently invalidates every subscription.
package main

import (
	"fmt"
	"os"

	"beauty-ai/internal/push"
)

func main() {
	private, public, err := push.GenerateKeys()
	if err != nil {
		fmt.Fprintln(os.Stderr, "generate:", err)
		os.Exit(1)
	}
	fmt.Printf("VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\nVAPID_SUBJECT=mailto:hello@hbshop.tj\n", public, private)
}
