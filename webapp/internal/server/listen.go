package server

import "net"

// listen binds addr. When addr is "127.0.0.1:4780" and that port is taken,
// it falls back to the next few ports so a second launch still works.
func listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, nil
	}
	host, port, splitErr := net.SplitHostPort(addr)
	if splitErr != nil || host != "127.0.0.1" || port != "4780" {
		return nil, err
	}
	for _, p := range []string{"4781", "4782", "4783", "4784", "4785"} {
		if ln, err2 := net.Listen("tcp", net.JoinHostPort(host, p)); err2 == nil {
			return ln, nil
		}
	}
	return nil, err
}
