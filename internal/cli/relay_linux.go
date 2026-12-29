package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"time"
)

func removeStaleSocket(path string) error {
	c, err := net.DialTimeout("unix", path, time.Second)
	if err == nil {
		c.Close()
		return errors.New("gateway socket already in use")
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return err
	}
	return os.Remove(path)
}

func checkSOCKS(network, addr string) error {
	c, err := net.DialTimeout(network, addr, time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return err
	}
	var reply [2]byte
	if _, err := io.ReadFull(c, reply[:]); err != nil {
		return err
	}
	if reply != [2]byte{5, 0} {
		return errors.New("gateway SOCKS5 handshake failed")
	}
	return nil
}

// Each connection resolves the socket afresh so a gateway restart does not
// require restarting containers. No server configuration enters the relay.
func runRelay(ctx context.Context, socket string, port int, container bool) error {
	host := "127.0.0.1"
	if container {
		if _, err := os.Stat("/.dockerenv"); err != nil {
			return errors.New("--container requires Docker")
		}
		host = "0.0.0.0"
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(host), Port: port})
	if err != nil {
		return err
	}
	defer ln.Close()
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	slots := make(chan struct{}, 512)
	for {
		c, err := ln.AcceptTCP()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("relay accept: %w", err)
		}
		select {
		case slots <- struct{}{}:
			go func() { defer func() { <-slots }(); forwardGateway(c, socket) }()
		default:
			c.Close()
		}
	}
}

type halfCloser interface {
	io.Writer
	CloseWrite() error
}

func forwardGateway(client *net.TCPConn, socket string) {
	defer client.Close()
	c, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	up := c.(*net.UnixConn)
	// Preserve TCP half-closes: an upstream response can follow the request EOF.
	done := make(chan struct{}, 2)
	copyStream := func(dst halfCloser, src io.Reader) {
		_, err := io.Copy(dst, src)
		dst.CloseWrite()
		if err != nil {
			client.Close()
			up.Close()
		}
		done <- struct{}{}
	}
	go copyStream(up, client)
	go copyStream(client, up)
	<-done
	select {
	case <-done:
	case <-time.After(30 * time.Second):
	}
}
