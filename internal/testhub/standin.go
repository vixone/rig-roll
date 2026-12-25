package testhub

import (
	"net"
	"net/http"
	"os"
	"path/filepath"

	"rigroll/internal/chat/telegram/standin"
)

// standIn serves a stand-in for Telegram while a test hub runs, and writes
// its address to <dir>/telegram. A message from a phone is put in with
//
//	curl -d '{"text":"hello"}' "$(cat .testhub/telegram)/control/say"
func standIn(l Layout) (url string, stop func(), err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	url = "http://" + ln.Addr().String()
	srv := &http.Server{Handler: standin.New()}
	go srv.Serve(ln)
	if err := os.WriteFile(filepath.Join(l.Dir, "telegram"), []byte(url+"\n"), 0o644); err != nil {
		srv.Close()
		return "", nil, err
	}
	return url, func() { srv.Close() }, nil
}
