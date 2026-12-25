// gate exposes only the Docker reads required by Blackbox on a private Unix socket.
package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"time"
)

var allowed = regexp.MustCompile(`^/(_ping|events|containers/json|containers/[a-f0-9]{12,64}/stats)$`)

func handler(upstream http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || !allowed.MatchString(r.URL.Path) || r.URL.RawPath != "" || r.ContentLength != 0 || len(r.TransferEncoding) > 0 || r.Header.Get("Upgrade") != "" {
			http.Error(w, "denied", 403)
			return
		}
		r.Header = make(http.Header)
		r.Host = "docker"
		upstream.ServeHTTP(w, r)
	})
}
func main() {
	target, _ := url.Parse("http://docker")
	p := httputil.NewSingleHostReverseProxy(target)
	p.FlushInterval = -1
	p.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", "/var/run/docker.sock")
	}}
	const socket = "/run/gate/docker.sock"
	os.Remove(socket)
	l, err := net.Listen("unix", socket)
	if err != nil {
		log.Fatal(err)
	}
	if err = os.Chmod(socket, 0666); err != nil {
		log.Fatal(err)
	}
	log.Fatal((&http.Server{Handler: handler(p), ReadHeaderTimeout: 5 * time.Second}).Serve(l))
}
