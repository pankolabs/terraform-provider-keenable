// Copyright (c) Saul O'Driscoll
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"errors"
	"net/http"
	"testing"

	keenable "github.com/keenableai/keenable-sdk/go"
)

func TestNewKeylessIgnoresEnvWhenExplicitlyEmpty(t *testing.T) {
	t.Setenv("KEENABLE_API_KEY", "keen_from_env")

	c, err := New(Config{
		APIKey:  "",
		BaseURL: "http://127.0.0.1:8080",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !c.Keyless() {
		t.Fatal("expected client to be keyless when Config.APIKey is empty")
	}
}

func TestNewAuthenticated(t *testing.T) {
	c, err := New(Config{
		APIKey:         "keen_test_123",
		BaseURL:        "http://127.0.0.1:8080",
		ClientSource:   "custom-app",
		TimeoutSeconds: 15,
		MaxRetries:     0,
		Version:        "1.0.0",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.Keyless() {
		t.Fatal("expected client to be authenticated when APIKey is provided")
	}
}

func TestNewRejectsInsecureRemoteBaseURL(t *testing.T) {
	_, err := New(Config{
		BaseURL: "http://api.example.com",
	})
	if err == nil {
		t.Fatal("expected error for non-localhost http:// base_url")
	}
}

func TestIsNotFound(t *testing.T) {
	notFound := &keenable.APIError{StatusCode: http.StatusNotFound, APICode: "not_found"}
	badReq := &keenable.APIError{StatusCode: http.StatusBadRequest, APICode: "invalid_request"}

	if !IsNotFound(notFound) {
		t.Fatal("expected IsNotFound to return true for 404 APIError")
	}
	if IsNotFound(badReq) {
		t.Fatal("expected IsNotFound to return false for 400 APIError")
	}
	if IsNotFound(errors.New("plain error")) {
		t.Fatal("expected IsNotFound to return false for non-APIError")
	}
}
