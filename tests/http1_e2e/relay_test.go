// Run inside an isolated test container with NEW_API_E2E_BIN pointing to the
// candidate server. All channels use the same TLS origin and SQLite database.
package http1_e2e

import (
	"bytes"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
)

type object = map[string]any

func TestHTTP1Channel(t *testing.T) {
	bin := os.Getenv("NEW_API_E2E_BIN")
	if bin == "" {
		t.Skip("set NEW_API_E2E_BIN in an isolated container")
	}
	type hit struct {
		proto, peer string
		size        int
	}
	hits := make(chan hit, 16)
	up := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		var body object
		if err != nil || common.Unmarshal(b, &body) != nil || r.URL.Path != "/v1/chat/completions" {
			http.Error(w, "bad request", 400)
			return
		}
		hits <- hit{r.Proto, r.RemoteAddr, len(b)}
		chunk := object{"id": "chatcmpl-mock", "model": body["model"], "created": 1700000000}
		usage := object{"prompt_tokens": 1024, "completion_tokens": 1, "total_tokens": 1025, "prompt_tokens_details": object{"cached_tokens": 512}}
		if body["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			chunk["object"] = "chat.completion.chunk"
			chunk["choices"] = []object{{"index": 0, "delta": object{"role": "assistant", "content": "OK"}, "finish_reason": nil}}
			send := func() {
				data, _ := common.Marshal(chunk)
				fmt.Fprintf(w, "data: %s\n\n", data)
				w.(http.Flusher).Flush()
			}
			send()
			chunk["choices"] = []object{{"index": 0, "delta": object{}, "finish_reason": "stop"}}
			send()
			chunk["choices"], chunk["usage"] = []object{}, usage
			send()
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		chunk["object"], chunk["usage"] = "chat.completion", usage
		chunk["choices"] = []object{{"index": 0, "message": object{"role": "assistant", "content": "OK"}, "finish_reason": "stop"}}
		data, _ := common.Marshal(chunk)
		_, _ = w.Write(data)
	}))
	up.EnableHTTP2 = true
	up.StartTLS()
	defer up.Close()
	dir := t.TempDir()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: up.Certificate().Raw})
	if err := os.WriteFile(dir+"/ca.pem", cert, 0600); err != nil {
		t.Fatal(err)
	}
	server := exec.Command(bin, "--port", "18357", "--log-dir", dir)
	server.Dir = dir
	server.Env = []string{"PATH=/usr/bin:/bin", "SSL_CERT_FILE=" + dir + "/ca.pem", "MEMORY_CACHE_ENABLED=true", "SYNC_FREQUENCY=1", "BATCH_UPDATE_ENABLED=false"}
	var log bytes.Buffer
	server.Stdout, server.Stderr = &log, &log
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = server.Process.Kill()
		_ = server.Wait()
		if t.Failed() {
			t.Log(log.String()[max(0, log.Len()-1800):])
		}
	}()
	const base = "http://127.0.0.1:18357"
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 20 * time.Second}
	defer client.CloseIdleConnections()
	for start := time.Now(); ; {
		if time.Since(start) > 25*time.Second {
			t.Fatal("server not ready")
		}
		if res, err := client.Get(base + "/api/status"); err == nil {
			res.Body.Close()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	token := ""
	call := func(path string, payload object) []byte {
		t.Helper()
		method := "POST"
		if payload == nil {
			method = "GET"
		}
		data, err := common.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest(method, base+path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("New-Api-User", "1")
		if token != "" {
			req.Header.Set("Authorization", "Bearer sk-"+token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %d %s %v", path, res.StatusCode, out[:min(400, len(out))], err)
		}
		return out
	}
	api := func(path string, data object) object {
		t.Helper()
		raw := call(path, data)
		var result object
		if common.Unmarshal(raw, &result) != nil || result["success"] != true {
			t.Fatalf("%s: %s", path, raw)
		}
		v, _ := result["data"].(object)
		return v
	}
	const pw = "LocalRelayTest1!"
	api("/api/setup", object{"username": "root", "password": pw, "confirmPassword": pw, "SelfUseModeEnabled": true})
	api("/api/user/login", object{"username": "root", "password": pw})
	api("/api/token/", object{"name": "e2e", "group": "default", "expired_time": -1, "unlimited_quota": true})
	item := api("/api/token/?p=1&size=100", nil)["items"].([]any)[0].(object)
	key := api(fmt.Sprintf("/api/token/%v/key", item["id"]), object{})["key"].(string)
	for model, setting := range map[string]string{"gpt-4o": "{}", "gpt-4o-mini": `{"http1_image_min_bytes":1048576}`, "gpt-4.1": `{"http1_image_min_bytes":0}`} {
		api("/api/channel/", object{"mode": "single", "channel": object{
			"name": model, "type": 1, "status": 1, "base_url": up.URL, "key": "mock",
			"models": model, "group": "default", "weight": 1, "setting": setting, "settings": "{}",
		}})
	}
	time.Sleep(2100 * time.Millisecond)
	token = key
	peers := map[string]string{}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		model, kind, want string
		stream            bool
	}{
		{"gpt-4o", "large", "HTTP/2.0", false},
		{"gpt-4o-mini", "large", "HTTP/1.1", true},
		{"gpt-4o-mini", "small", "HTTP/2.0", true},
		{"gpt-4o-mini", "text", "HTTP/2.0", true},
		{"gpt-4.1", "large", "HTTP/2.0", true},
		{"gpt-4o-mini", "large", "HTTP/1.1", false},
		{"gpt-4o", "large", "HTTP/2.0", false},
	} {
		model, stream := tc.model, tc.stream
		var content any = strings.Repeat("large test request ", 64000)
		if tc.kind != "text" {
			image := png
			if tc.kind == "large" {
				image = append(image, make([]byte, 900000)...)
			}
			url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
			content = []object{{"type": "text", "text": "describe"}, {"type": "image_url", "image_url": object{"url": url}}}
		}
		body := object{"model": model, "stream": stream, "messages": []object{{"role": "user", "content": content}}}
		if stream {
			body["stream_options"] = object{"include_usage": true}
		}
		raw := string(call("/v1/chat/completions", body))
		if !strings.Contains(raw, "OK") || !strings.Contains(raw, "cached_tokens") || strings.Contains(raw, "[DONE]") != stream {
			t.Fatalf("unexpected response: %.500s", raw)
		}
		var got hit
		select {
		case got = <-hits:
		default:
			t.Fatal("no upstream request")
		}
		if prev := peers[tc.want]; prev != "" && prev != got.peer {
			t.Fatalf("%s connection not reused", tc.want)
		}
		peers[tc.want] = got.peer
		t.Logf("%s %s stream=%v %+v", model, tc.kind, stream, got)
		if got.proto != tc.want || (got.size >= 1<<20) != (tc.kind != "small") {
			t.Fatalf("expected %s for %s", tc.want, tc.kind)
		}
	}
}
