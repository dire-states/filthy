// filthy serves the explorer page and proxies its read-only JSON-RPC calls to
// a Lotus full node. The page can talk to a node that sends CORS headers (Glif)
// on its own; this proxy is for nodes that don't (a plain Lotus daemon).
//
// Only the read methods the page uses are forwarded. The proxy never calls a
// miner and never forwards anything that signs, sends or changes node state.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

//go:embed index.html
var page []byte

// allowed is every method the page calls, all read-only.
var allowed = map[string]bool{}

func init() {
	for _, m := range []string{
		"StateNetworkName", "StateNetworkVersion", "StateGetNetworkParams",
		"ChainHead", "ChainGetTipSet", "ChainGetTipSetByHeight", "ChainGetBlock",
		"ChainGetBlockMessages", "ChainGetParentMessages", "ChainGetParentReceipts",
		"ChainGetMessagesInTipset", "ChainGetMessage", "ChainGetEvents", "ChainReadObj",
		"StateSearchMsg", "StateDecodeParams", "MpoolPending",
		"StateGetActor", "StateReadState", "StateLookupID", "StateLookupRobustAddress",
		"StateAccountKey", "FilecoinAddressToEthAddress", "EthAddressToFilecoinAddress",
		"StateListMiners", "StateMinerInfo", "StateMinerPower", "StateMinerSectorCount",
		"StateMinerDeadlines", "StateMinerProvingDeadline", "StateMarketBalance",
	} {
		allowed["Filecoin."+m] = true
	}
}

const maxRequest = 1 << 20

type proxy struct {
	node   string
	token  string
	label  string
	client *http.Client
}

func main() {
	node := flag.String("node", "", "Lotus full node JSON-RPC URL, e.g. http://127.0.0.1:1234/rpc/v1 (required)")
	tokenFile := flag.String("token-file", "", "optional file with a Lotus API token (read permission is enough)")
	listen := flag.String("listen", "127.0.0.1:8650", "address to serve the explorer on")
	flag.Parse()
	if *node == "" {
		fmt.Fprintln(os.Stderr, "filthy: -node is required")
		flag.Usage()
		os.Exit(2)
	}
	p, err := newProxy(*node, *tokenFile)
	if err != nil {
		log.Fatalf("filthy: %v", err)
	}
	log.Printf("filthy: serving on http://%s, node %s", *listen, p.label)
	srv := &http.Server{Addr: *listen, Handler: p.routes(), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func newProxy(node, tokenFile string) (*proxy, error) {
	u, err := url.Parse(node)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("-node %q: want an http(s) URL", node)
	}
	p := &proxy{node: node, label: u.Host, client: &http.Client{Timeout: 2 * time.Minute}}
	if tokenFile != "" {
		st, err := os.Stat(tokenFile)
		if err != nil {
			return nil, err
		}
		if st.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("token file %s is readable by group or others; chmod 600 it", tokenFile)
		}
		b, err := os.ReadFile(tokenFile)
		if err != nil {
			return nil, err
		}
		p.token = strings.TrimSpace(string(b))
	}
	return p, nil
}

func (p *proxy) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", p.servePage)
	mux.HandleFunc("GET /index.html", p.servePage)
	mux.HandleFunc("GET /filthy.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"node": p.label})
	})
	mux.HandleFunc("POST /rpc", p.serveRPC)
	return mux
}

func (p *proxy) servePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(page)
}

type rpcRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
}

func rpcError(w http.ResponseWriter, status int, id json.RawMessage, code int, msg string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0", "id": id,
		"error": map[string]any{"code": code, "message": msg},
	})
}

func (p *proxy) serveRPC(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			rpcError(w, http.StatusRequestEntityTooLarge, nil, -32600, "request too large")
			return
		}
		rpcError(w, http.StatusBadRequest, nil, -32700, "could not read request")
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		rpcError(w, http.StatusBadRequest, nil, -32600, "one JSON-RPC request object expected (no batches)")
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(trimmed, &req); err != nil {
		rpcError(w, http.StatusBadRequest, nil, -32700, "parse error")
		return
	}
	if !allowed[req.Method] {
		rpcError(w, http.StatusForbidden, req.ID, -32601, fmt.Sprintf("method %q is not allowed by filthy (read-only explorer)", req.Method))
		return
	}
	out, err := http.NewRequestWithContext(r.Context(), http.MethodPost, p.node, bytes.NewReader(trimmed))
	if err != nil {
		rpcError(w, http.StatusInternalServerError, req.ID, -32603, "internal error")
		return
	}
	out.Header.Set("Content-Type", "application/json")
	if p.token != "" {
		out.Header.Set("Authorization", "Bearer "+p.token)
	}
	resp, err := p.client.Do(out)
	if err != nil {
		rpcError(w, http.StatusBadGateway, req.ID, -32603, "node unreachable: "+redact(err.Error(), p.token))
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

func redact(s, token string) string {
	if token == "" {
		return s
	}
	return strings.ReplaceAll(s, token, "<token>")
}
