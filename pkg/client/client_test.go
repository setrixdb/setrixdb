// Copyright (c) 2026 SetrixDB
// SPDX-License-Identifier: Apache-2.0

package client_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/setrixdb/setrixdb/pkg/client"
)

// fakeServer replica as rotas do setrixdb-server sem subir o servidor real.
type fakeServer struct {
	mu    sync.Mutex
	sets  map[string]map[uint64]bool
	token string
	calls []string
}

func newFake(token string) *fakeServer {
	return &fakeServer{sets: map[string]map[uint64]bool{}, token: token}
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)

	if f.token != "" && r.Header.Get("Authorization") != "Bearer "+f.token {
		writeJSON(w, 401, map[string]string{"error": "não autorizado"})
		return
	}
	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/health":
		writeJSON(w, 200, map[string]string{"status": "ok", "version": "0.1.1", "engine": "setrixdb"})
	case r.Method == http.MethodGet && path == "/sets":
		names := make([]string, 0, len(f.sets))
		for n := range f.sets {
			names = append(names, n)
		}
		writeJSON(w, 200, map[string]any{"sets": names, "count": len(names)})
	case r.Method == http.MethodPut && len(path) > len("/sets/"):
		var body struct {
			IDs []uint64 `json:"ids"`
		}
		if r.Header.Get("Content-Type") != "application/json" {
			writeJSON(w, 400, map[string]string{"error": "Content-Type deve ser application/json"})
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "JSON inválido"})
			return
		}
		name := path[len("/sets/"):]
		set := map[uint64]bool{}
		for _, id := range body.IDs {
			set[id] = true
		}
		f.sets[name] = set
		writeJSON(w, 201, map[string]any{"name": name, "count": len(set), "persisted": false})
	case r.Method == http.MethodDelete && len(path) > len("/sets/"):
		name := path[len("/sets/"):]
		if _, ok := f.sets[name]; !ok {
			writeJSON(w, 404, map[string]string{"error": "conjunto não encontrado: " + name})
			return
		}
		delete(f.sets, name)
		writeJSON(w, 200, map[string]any{"deleted": name})
	case r.Method == http.MethodGet && len(path) > len("/sets/") && hasSuffix(path, "/has"):
		name := path[len("/sets/") : len(path)-len("/has")]
		set, ok := f.sets[name]
		if !ok {
			writeJSON(w, 404, map[string]string{"error": "conjunto não encontrado: " + name})
			return
		}
		var id uint64
		for _, c := range r.URL.Query().Get("id") {
			id = id*10 + uint64(c-'0')
		}
		writeJSON(w, 200, map[string]any{"id": id, "member": set[id], "set": name})
	case r.Method == http.MethodGet && len(path) > len("/sets/"):
		name := path[len("/sets/"):]
		set, ok := f.sets[name]
		if !ok {
			writeJSON(w, 404, map[string]string{"error": "conjunto não encontrado: " + name})
			return
		}
		writeJSON(w, 200, map[string]any{"name": name, "count": len(set)})
	case r.Method == http.MethodPost && (path == "/intersect" || path == "/union"):
		var body struct {
			Sets []string `json:"sets"`
			List bool     `json:"list"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Sets) < 2 {
			writeJSON(w, 400, map[string]string{"error": "corpo inválido"})
			return
		}
		parts := make([]map[uint64]bool, 0, len(body.Sets))
		for _, n := range body.Sets {
			set, ok := f.sets[n]
			if !ok {
				writeJSON(w, 404, map[string]string{"error": "conjunto não encontrado: " + n})
				return
			}
			parts = append(parts, set)
		}
		ids := combine(parts, path == "/intersect")
		resp := map[string]any{"count": len(ids), "sets": body.Sets}
		if body.List {
			resp["ids"] = ids
		}
		writeJSON(w, 200, resp)
	default:
		writeJSON(w, 404, map[string]string{"error": "rota não encontrada"})
	}
}

func combine(parts []map[uint64]bool, intersect bool) []uint64 {
	ids := []uint64{}
	seen := map[uint64]int{}
	for _, p := range parts {
		for id := range p {
			seen[id]++
		}
	}
	for id, n := range seen {
		if intersect && n == len(parts) {
			ids = append(ids, id)
		}
		if !intersect && n >= 1 {
			ids = append(ids, id)
		}
	}
	return ids
}

func hasSuffix(s, suf string) bool { return len(s) >= len(suf) && s[len(s)-len(suf):] == suf }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func TestPutGetHasDelete(t *testing.T) {
	fake := newFake("")
	ts := httptest.NewServer(fake)
	defer ts.Close()

	c := client.New(ts.URL + "/") // barra final tem que ser tolerada

	if err := c.PutSet("a", []uint64{1, 2, 3}); err != nil {
		t.Fatalf("PutSet: %v", err)
	}
	if err := c.PutSet("b", []uint64{3, 4, 5, 5}); err != nil {
		t.Fatalf("PutSet b: %v", err)
	}

	info, err := c.SetInfo("a")
	if err != nil || info.Count != 3 || info.Name != "a" {
		t.Fatalf("SetInfo = %+v, %v", info, err)
	}

	has, err := c.Has("a", 2)
	if err != nil || !has {
		t.Fatalf("Has(2) = %v, %v", has, err)
	}
	has, err = c.Has("a", 9)
	if err != nil || has {
		t.Fatalf("Has(9) = %v, %v", has, err)
	}

	sets, err := c.Sets()
	if err != nil || len(sets) != 2 {
		t.Fatalf("Sets = %v, %v", sets, err)
	}

	h, err := c.Health()
	if err != nil || h.Status != "ok" || h.Version == "" {
		t.Fatalf("Health = %+v, %v", h, err)
	}

	if err := c.DeleteSet("b"); err != nil {
		t.Fatalf("DeleteSet: %v", err)
	}
	if _, err := c.SetInfo("b"); err == nil {
		t.Fatal("esperava erro para conjunto removido")
	}
}

func TestIntersectAndUnion(t *testing.T) {
	ts := httptest.NewServer(newFake(""))
	defer ts.Close()
	c := client.New(ts.URL)
	mustPut(t, c, "a", []uint64{1, 2, 3})
	mustPut(t, c, "b", []uint64{3, 4, 5})

	n, err := c.Intersect("a", "b")
	if err != nil || n != 1 {
		t.Fatalf("Intersect = %d, %v (esperado 1)", n, err)
	}
	ids, err := c.IntersectIDs("a", "b")
	if err != nil || len(ids) != 1 || ids[0] != 3 {
		t.Fatalf("IntersectIDs = %v, %v (esperado [3])", ids, err)
	}
	n, err = c.Union("a", "b")
	if err != nil || n != 5 {
		t.Fatalf("Union = %d, %v (esperado 5)", n, err)
	}
	ids, err = c.UnionIDs("a", "b")
	if err != nil || len(ids) != 5 {
		t.Fatalf("UnionIDs = %v, %v (esperado 5 ids)", ids, err)
	}
}

func TestErrors(t *testing.T) {
	fake := newFake("s3cr3t")
	ts := httptest.NewServer(fake)
	defer ts.Close()

	// Sem token → 401 tipado.
	c := client.New(ts.URL)
	err := c.PutSet("a", []uint64{1})
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("esperava APIError 401, veio %v", err)
	}

	// Com token → funciona; conjunto inexistente → 404 com IsNotFound.
	c = client.New(ts.URL, client.WithToken("s3cr3t"))
	if err := c.PutSet("a", []uint64{1}); err != nil {
		t.Fatalf("PutSet com token: %v", err)
	}
	_, err = c.SetInfo("nao-existe")
	if !errors.As(err, &apiErr) || !apiErr.IsNotFound() {
		t.Fatalf("esperava 404 IsNotFound, veio %v", err)
	}

	// Validação local antes de sair na rede.
	if _, err := c.Intersect("a"); err == nil {
		t.Fatal("Intersect com 1 conjunto deveria falhar")
	}
	if err := c.PutSet("", []uint64{1}); err == nil {
		t.Fatal("PutSet com nome vazio deveria falhar")
	}

	// Servidor fora do ar → erro de rede (não pânico).
	c = client.New("http://127.0.0.1:1")
	if _, err := c.Health(); err == nil {
		t.Fatal("Health em servidor fora do ar deveria falhar")
	}
}

func TestPutEmptySet(t *testing.T) {
	ts := httptest.NewServer(newFake(""))
	defer ts.Close()
	c := client.New(ts.URL)

	if err := c.PutSet("vazio", nil); err != nil {
		t.Fatalf("PutSet vazio: %v", err)
	}
	info, err := c.SetInfo("vazio")
	if err != nil || info.Count != 0 {
		t.Fatalf("SetInfo = %+v, %v", info, err)
	}
}

func mustPut(t *testing.T, c *client.Client, name string, ids []uint64) {
	t.Helper()
	if err := c.PutSet(name, ids); err != nil {
		t.Fatalf("PutSet(%s): %v", name, err)
	}
}
