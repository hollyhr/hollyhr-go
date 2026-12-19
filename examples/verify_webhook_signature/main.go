// Webhook signature verification example for the HollyHR Go SDK.
package main

import (
	"fmt"
	"log"
	"os"

	hollyhr "github.com/hollyhr/hollyhr-go"
)

func main() {
	secret := os.Getenv("HOLLYHR_WEBHOOK_SECRET")
	payloadPath := os.Getenv("HOLLYHR_WEBHOOK_PAYLOAD_PATH")
	signatureHeader := os.Getenv("HOLLYHR_WEBHOOK_SIGNATURE")
	timestampHeader := os.Getenv("HOLLYHR_WEBHOOK_TIMESTAMP")

	if secret == "" || payloadPath == "" || signatureHeader == "" || timestampHeader == "" {
		log.Fatal("Set HOLLYHR_WEBHOOK_SECRET, HOLLYHR_WEBHOOK_PAYLOAD_PATH, HOLLYHR_WEBHOOK_SIGNATURE, and HOLLYHR_WEBHOOK_TIMESTAMP.")
	}

	payload, err := os.ReadFile(payloadPath)
	if err != nil {
		log.Fatal(err)
	}

	valid := hollyhr.VerifyWebhookSignature(hollyhr.VerifyWebhookParams{
		Payload:         payload,
		Secret:          secret,
		SignatureHeader: signatureHeader,
		TimestampHeader: timestampHeader,
	})
	if !valid {
		fmt.Fprintln(os.Stderr, "Webhook signature is invalid or outside replay tolerance.")
		os.Exit(1)
	}

	fmt.Println("Webhook signature is valid.")
}
