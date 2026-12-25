package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRepositoryEncryptionMetadata(t *testing.T) {
	dir := t.TempDir()
	api := startServer(t, dir)
	owner := api.register(t, "alice")
	other := api.register(t, "bob")
	other.request(t, "PUT", "/blocks/"+strings.Repeat("a", 64), []byte("existing"), 204)
	other.request(t, "PUT", "/encryption", []byte("new"), 409)
	other.base = owner.base
	const path = "/encryption"
	data := []byte("opaque repository metadata")
	owner.request(t, "GET", path, nil, 404)
	other.request(t, "PUT", path, data, 404)
	owner.request(t, "PUT", path, nil, 400)
	owner.request(t, "PUT", path, make([]byte, 4097), 413)
	owner.request(t, "PUT", path, data, 204)
	owner.request(t, "PUT", path, []byte("replacement"), 409)
	other.request(t, "GET", path, nil, 404)
	api.server.Close()
	api.store.Close()
	owner = startServer(t, dir).login(t, "alice")
	if got := owner.request(t, "GET", path, nil, 200); !bytes.Equal(got, data) {
		t.Fatal("metadata changed after restart")
	}
}
