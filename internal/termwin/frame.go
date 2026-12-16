// Copyright (c) 2026 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// Package termwin shows an SSH shell in a console window of its own.
//
// The program starts itself again with Flag; that copy (RunRelay) opens a
// console, puts it in virtual terminal mode and relays between the console
// and the program over its standard input and output: no network port and
// no named pipe. Messages in both directions are frames: a type byte, the
// payload length (uint32, little endian) and the payload.
package termwin

import (
	"encoding/binary"
	"errors"
	"io"
)

// Frame types from the program to the window.
const (
	frameOutput = 'o' // shell output, UTF-8 with escape sequences
	frameTitle  = 't' // window title
	frameFront  = 'f' // bring the window to the front
)

// Frame types from the window to the program.
const (
	frameInput = 'i' // typed keys, UTF-8 with escape sequences
	frameSize  = 's' // window size: cols, rows (uint16 each)
)

// maxFrame bounds a payload; larger output is sent in several frames.
const maxFrame = 1 << 20

var errFrameTooLarge = errors.New("termwin: frame too large")

func writeFrame(w io.Writer, typ byte, payload []byte) error {
	for {
		n := min(len(payload), maxFrame)
		buf := make([]byte, 5+n)
		buf[0] = typ
		binary.LittleEndian.PutUint32(buf[1:5], uint32(n))
		copy(buf[5:], payload[:n])
		if _, err := w.Write(buf); err != nil {
			return err
		}
		payload = payload[n:]
		if len(payload) == 0 {
			return nil
		}
	}
}

func readFrame(r io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.LittleEndian.Uint32(head[1:5])
	if n > maxFrame {
		return 0, nil, errFrameTooLarge
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return 0, nil, err
	}
	return head[0], payload, nil
}

func sizePayload(cols, rows int) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint16(b[0:2], uint16(cols))
	binary.LittleEndian.PutUint16(b[2:4], uint16(rows))
	return b[:]
}

func parseSize(b []byte) (cols, rows int, ok bool) {
	if len(b) != 4 {
		return 0, 0, false
	}
	return int(binary.LittleEndian.Uint16(b[0:2])), int(binary.LittleEndian.Uint16(b[2:4])), true
}
