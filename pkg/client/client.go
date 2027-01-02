// Copyright (c) 2026 SetrixDB
// SPDX-License-Identifier: Apache-2.0

// Package client é o cliente Go da API HTTP/JSON do setrixdb-server.
//
//	c := client.New("http://localhost:8080")
//	if err := c.PutSet("a", []uint64{1, 2, 3}); err != nil { ... }
//	n, err := c.Intersect("a", "b")
//
// O cliente não tem dependências além da biblioteca padrão. Todas as chamadas
// devolvem erro tipado (*APIError) quando o servidor responde fora da faixa 2xx.
package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultTimeout é o timeout usado pelo http.Client criado por New quando o
// chamador não passa WithHTTPClient.
const DefaultTimeout = 30 * time.Second

// APIError é uma resposta de erro do servidor (4xx/5xx).
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("setrixdb: HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("setrixdb: HTTP %d: %s", e.StatusCode, e.Message)
}

// IsNotFound informa se o erro é um 404 (conjunto não encontrado).
func (e *APIError) IsNotFound() bool { return e.StatusCode == http.StatusNotFound }

// Client fala com um setrixdb-server.
type Client struct {
	baseURL string
	hc      *http.Client
	token   string
}

// Option configura o Client.
type Option func(*Client)

// WithToken define o token Bearer enviado em todas as requisições
// (o mesmo -token do setrixdb-server). Vazio = sem autenticação.
func WithToken(token string) Option {
	return func(c *Client) { c.token = token }
}

// WithHTTPClient usa um http.Client próprio (timeout, transporte, TLS...).
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.hc = hc
		}
	}
}

// New cria um cliente apontando para baseURL (ex.: "http://localhost:8080").
// A barra final é aceita e ignorada.
func New(baseURL string, opts ...Option) *Client {
	c := &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		hc:      &http.Client{Timeout: DefaultTimeout},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Health é a resposta de GET /health.
type Health struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Engine  string `json:"engine"`
}

// Health consulta GET /health.
func (c *Client) Health() (Health, error) {
	var h Health
	err := c.do(http.MethodGet, "/health", nil, &h)
	return h, err
}

// Sets lista os nomes dos conjuntos carregados (GET /sets).
func (c *Client) Sets() ([]string, error) {
	var out struct {
		Sets  []string `json:"sets"`
		Count int      `json:"count"`
	}
	if err := c.do(http.MethodGet, "/sets", nil, &out); err != nil {
		return nil, err
	}
	return out.Sets, nil
}

// PutSet cria (ou substitui) o conjunto name com os ids informados.
func (c *Client) PutSet(name string, ids []uint64) error {
	if name == "" {
		return errors.New("setrixdb: nome do conjunto obrigatório")
	}
	body := map[string]any{"ids": ids}
	if ids == nil {
		body["ids"] = []uint64{}
	}
	return c.do(http.MethodPut, "/sets/"+url.PathEscape(name), body, nil)
}

// DeleteSet remove o conjunto (DELETE /sets/{name}).
func (c *Client) DeleteSet(name string) error {
	return c.do(http.MethodDelete, "/sets/"+url.PathEscape(name), nil, nil)
}

// Info é o resumo de um conjunto (GET /sets/{name}).
type Info struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// SetInfo devolve o tamanho do conjunto.
func (c *Client) SetInfo(name string) (Info, error) {
	var info Info
	err := c.do(http.MethodGet, "/sets/"+url.PathEscape(name), nil, &info)
	return info, err
}

// Has informa se id pertence ao conjunto name.
func (c *Client) Has(name string, id uint64) (bool, error) {
	var out struct {
		ID     uint64 `json:"id"`
		Member bool   `json:"member"`
		Set    string `json:"set"`
	}
	path := "/sets/" + url.PathEscape(name) + "/has?id=" + strconv.FormatUint(id, 10)
	if err := c.do(http.MethodGet, path, nil, &out); err != nil {
		return false, err
	}
	return out.Member, nil
}

// Intersect devolve o tamanho da interseção dos conjuntos (POST /intersect).
func (c *Client) Intersect(names ...string) (int, error) {
	return c.combine("/intersect", false, names...)
}

// IntersectIDs devolve os IDs da interseção (POST /intersect com list=true).
func (c *Client) IntersectIDs(names ...string) ([]uint64, error) {
	return c.combineIDs("/intersect", names...)
}

// Union devolve o tamanho da união dos conjuntos (POST /union).
func (c *Client) Union(names ...string) (int, error) {
	return c.combine("/union", false, names...)
}

// UnionIDs devolve os IDs da união (POST /union com list=true).
func (c *Client) UnionIDs(names ...string) ([]uint64, error) {
	return c.combineIDs("/union", names...)
}

func (c *Client) combine(path string, list bool, names ...string) (int, error) {
	if len(names) < 2 {
		return 0, errors.New("setrixdb: informe ao menos 2 conjuntos")
	}
	var out struct {
		Count int `json:"count"`
	}
	err := c.do(http.MethodPost, path, map[string]any{"sets": names, "list": list}, &out)
	return out.Count, err
}

func (c *Client) combineIDs(path string, names ...string) ([]uint64, error) {
	if len(names) < 2 {
		return nil, errors.New("setrixdb: informe ao menos 2 conjuntos")
	}
	var out struct {
		Count int      `json:"count"`
		IDs   []uint64 `json:"ids"`
	}
	if err := c.do(http.MethodPost, path, map[string]any{"sets": names, "list": true}, &out); err != nil {
		return nil, err
	}
	if out.IDs == nil {
		out.IDs = []uint64{}
	}
	return out.IDs, nil
}

// do executa a requisição; body (se não nil) vai em JSON e resp (se não nil)
// é preenchida com o JSON da resposta.
func (c *Client) do(method, path string, body, resp any) error {
	var rdr io.Reader
	if body != nil {
		enc, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("setrixdb: não foi possível serializar o corpo: %w", err)
		}
		rdr = bytes.NewReader(enc)
	}
	req, err := http.NewRequest(method, c.baseURL+path, rdr)
	if err != nil {
		return fmt.Errorf("setrixdb: requisição inválida: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	res, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("setrixdb: falha de rede: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return newAPIError(res)
	}
	if resp == nil || res.StatusCode == http.StatusNoContent {
		io.Copy(io.Discard, res.Body)
		return nil
	}
	if err := json.NewDecoder(res.Body).Decode(resp); err != nil {
		return fmt.Errorf("setrixdb: resposta inválida: %w", err)
	}
	return nil
}

func newAPIError(res *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	apiErr := &APIError{StatusCode: res.StatusCode}
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &payload) == nil && payload.Error != "" {
		apiErr.Message = payload.Error
	} else {
		apiErr.Message = strings.TrimSpace(string(raw))
	}
	return apiErr
}
