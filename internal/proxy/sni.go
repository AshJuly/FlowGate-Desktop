package proxy

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"time"
)

// peekTLSClientHello reads the initial TLS ClientHello record (if present) with a short deadline,
// extracts the SNI server_name without modifying traffic, and returns a Conn that replays all read bytes.
func peekTLSClientHello(conn net.Conn) (sni string, wrapped net.Conn) {
	_ = conn.SetReadDeadline(time.Now().Add(180 * time.Millisecond))
	defer func() {
		_ = conn.SetReadDeadline(time.Time{})
	}()

	var hdr [5]byte
	n, err := io.ReadFull(conn, hdr[:])
	if n == 0 {
		return "", conn
	}
	buf := make([]byte, n)
	copy(buf, hdr[:n])

	// TLS Handshake record type = 0x16, major version = 0x03
	if err != nil || n < 5 || hdr[0] != 0x16 || hdr[1] != 0x03 {
		return "", &replayConn{Conn: conn, reader: io.MultiReader(bytes.NewReader(buf), conn)}
	}

	recLen := int(binary.BigEndian.Uint16(hdr[3:5]))
	if recLen <= 0 || recLen > 16384 {
		return "", &replayConn{Conn: conn, reader: io.MultiReader(bytes.NewReader(buf), conn)}
	}

	body := make([]byte, recLen)
	bn, _ := io.ReadFull(conn, body)
	full := make([]byte, 0, 5+bn)
	full = append(full, hdr[:]...)
	full = append(full, body[:bn]...)

	sni = parseSNIFromHandshake(body[:bn])
	return sni, &replayConn{Conn: conn, reader: io.MultiReader(bytes.NewReader(full), conn)}
}

type replayConn struct {
	net.Conn
	reader io.Reader
}

func (r *replayConn) Read(p []byte) (int, error) {
	return r.reader.Read(p)
}

func parseSNIFromHandshake(b []byte) string {
	// Handshake message: type (1) == 0x01 (ClientHello), length (3), version (2), random (32)
	if len(b) < 42 || b[0] != 0x01 {
		return ""
	}
	pos := 4 + 2 + 32
	if pos >= len(b) {
		return ""
	}
	// Session ID
	sidLen := int(b[pos])
	pos += 1 + sidLen
	if pos+2 > len(b) {
		return ""
	}
	// Cipher Suites
	csLen := int(binary.BigEndian.Uint16(b[pos : pos+2]))
	pos += 2 + csLen
	if pos+1 > len(b) {
		return ""
	}
	// Compression Methods
	compLen := int(b[pos])
	pos += 1 + compLen
	if pos+2 > len(b) {
		return ""
	}
	// Extensions
	extTotal := int(binary.BigEndian.Uint16(b[pos : pos+2]))
	pos += 2
	end := pos + extTotal
	if end > len(b) {
		end = len(b)
	}

	for pos+4 <= end {
		extType := binary.BigEndian.Uint16(b[pos : pos+2])
		extLen := int(binary.BigEndian.Uint16(b[pos+2 : pos+4]))
		pos += 4
		if pos+extLen > end {
			break
		}
		if extType == 0x0000 && extLen >= 5 {
			// ServerNameList length (2), NameType (1) == 0x00, HostName length (2)
			extData := b[pos : pos+extLen]
			listLen := int(binary.BigEndian.Uint16(extData[0:2]))
			p := 2
			listEnd := 2 + listLen
			if listEnd > len(extData) {
				listEnd = len(extData)
			}
			for p+3 <= listEnd {
				nameType := extData[p]
				nameLen := int(binary.BigEndian.Uint16(extData[p+1 : p+3]))
				p += 3
				if p+nameLen > listEnd {
					break
				}
				if nameType == 0x00 && nameLen > 0 {
					return string(extData[p : p+nameLen])
				}
				p += nameLen
			}
		}
		pos += extLen
	}
	return ""
}
