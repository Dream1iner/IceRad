package main

import (
	"bufio"
	"errors"
)

var errNoMP3 = errors.New("no MP3 found in the stream")

// syncMP3 skips to the first whole frame. A live stream starts at an arbitrary
// point where random bytes can look like a header, so a frame only counts
// if another one follows right after it.
func syncMP3(r *bufio.Reader) error {
	for range 64 << 10 {
		head, err := r.Peek(4)
		if err != nil {
			return err
		}
		if n := frameLength(head); n > 0 {
			two, err := r.Peek(n + 4)
			if err != nil {
				return err
			}
			// Neighbouring frames share version, layer and sample rate.
			if frameLength(two[n:]) > 0 && two[n+1]&0xfe == two[1]&0xfe && two[n+2]&0x0c == two[2]&0x0c {
				return nil
			}
		}
		r.Discard(1)
	}
	return errNoMP3
}

var (
	bitratesV1 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	bitratesV2 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
	ratesV1    = [4]int{44100, 48000, 32000}
)

// frameLength returns the length of a Layer III frame, or 0 if h is not its header.
func frameLength(h []byte) int {
	if h[0] != 0xff || h[1]&0xe0 != 0xe0 || h[1]&0x06 != 0x02 {
		return 0
	}
	bitrate, rate := int(h[2]>>4), ratesV1[h[2]>>2&3]
	padding := int(h[2] >> 1 & 1)
	if rate == 0 {
		return 0
	}
	switch h[1] >> 3 & 3 {
	case 3: // MPEG-1
		bitrate = bitratesV1[bitrate]
		if bitrate == 0 {
			return 0
		}
		return 144*bitrate*1000/rate + padding
	case 2: // MPEG-2
		bitrate = bitratesV2[bitrate]
		if bitrate == 0 {
			return 0
		}
		return 72*bitrate*1000/(rate/2) + padding
	}
	return 0
}
