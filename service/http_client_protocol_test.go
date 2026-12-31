package service

import (
	"net/http"
	"testing"
)

func TestChannelHTTP1Pools(t *testing.T) {
	old, oldH1 := httpClient, http1Client
	InitHttpClient()
	t.Cleanup(func() {
		httpClient.CloseIdleConnections()
		http1Client.CloseIdleConnections()
		httpClient, http1Client = old, oldH1
		ResetProxyClientCache()
	})
	for _, proxyURL := range []string{"", "http://localhost:8888", "https://localhost:8888", "socks5://localhost:1080", "socks5h://localhost:1080"} {
		t.Run(proxyURL, func(t *testing.T) {
			defaultClient, err := GetHttpClientWithProxy(proxyURL)
			if err != nil {
				t.Fatal(err)
			}
			h1, err := GetRelayHttpClient(proxyURL, true)
			if err != nil {
				t.Fatal(err)
			}
			again, err := GetRelayHttpClient(proxyURL, true)
			if err != nil || h1 != again || h1.Transport == defaultClient.Transport {
				t.Fatal("expected separate, reusable connection pools")
			}
			normal, err := GetRelayHttpClient(proxyURL, false)
			if err != nil || normal != defaultClient || !normal.Transport.(*http.Transport).ForceAttemptHTTP2 {
				t.Fatal("default client changed")
			}
			tr := h1.Transport.(*http.Transport)
			if tr.Protocols == nil || !tr.Protocols.HTTP1() || tr.Protocols.HTTP2() || tr.DisableKeepAlives || h1.Timeout != normal.Timeout {
				t.Fatal("unexpected HTTP/1.1 transport settings")
			}
		})
	}
}
