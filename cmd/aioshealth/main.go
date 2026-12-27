// aioshealth probes the container-local management listener without a shell.
package main

import (
	"net/http"
	"os"
	"time"
)

func main() {
	request, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:7400/healthz", nil)
	request.Host = os.Getenv("AIOS_WEB_PUBLIC_HOST")
	if request.Host == "" {
		request.Host = "127.0.0.1:7400"
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		os.Exit(1)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		os.Exit(1)
	}
}
