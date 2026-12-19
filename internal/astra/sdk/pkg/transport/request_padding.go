package transport

import (
	"bytes"
	cryptorand "crypto/rand"
	"encoding/binary"
	"net/http"
	"strings"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/transportprofile"
)

const (
	// unpaddedOneIn sends one request out of four without a padding header.
	unpaddedOneIn = 4
	// paddingHeaderOverhead is the wire size of "X-Astra-Padding: \r\n".
	paddingHeaderOverhead = len("X-Astra-Padding: \r\n")
)

// choosePaddedSize picks a random wire size for the record or returns 0 when
// this request stays unpadded. One in four calls returns 0. Padded calls pick
// one of the first two overlapping bands that can hold base, then a random
// size inside that band (the upper boundary is excluded). The first band
// starts at the ordinary request size, so outputs include values near 155 and
// values above 512; adjacent bands overlap.
func choosePaddedSize(base int) int {
	var b [16]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		return 0
	}
	if int(b[0])%unpaddedOneIn == 0 {
		return 0
	}
	first, second := -1, -1
	for i, band := range transportprofile.HelloBands {
		if base < band.Max {
			if first < 0 {
				first = i
			} else {
				second = i
				break
			}
		}
	}
	idx := first
	if second >= 0 && b[1]&1 == 1 {
		idx = second
	}
	if idx < 0 {
		return 0
	}
	band := transportprofile.HelloBands[idx]
	low := band.Min
	if low <= base {
		low = base + 1
	}
	high := band.Max - 1
	if low > high {
		return 0
	}
	span := uint64(high - low + 1)
	return low + int(binary.BigEndian.Uint64(b[2:10])%span)
}

// padRequestToBucket pads the encrypted HTTP request record to a random size
// inside one of the overlapping fixed bands, or leaves one in four requests
// without padding. Go crypto/tls cannot add an RFC 7685 extension to an ECH
// ClientHello without breaking HPKE AAD/transcript, so the bucket padding is
// applied to the application record after the handshake. Requests with a body
// and requests above the 16384-byte upper bound are not padded.
func padRequestToBucket(req *http.Request) error {
	if req.Body != nil && req.Body != http.NoBody {
		return nil
	}
	req.Header.Del("X-Astra-Padding")
	var buf bytes.Buffer
	if err := req.Write(&buf); err != nil {
		return ErrHTTPSRequest
	}
	// The Go HTTP transport writes the request in two TLS application records;
	// each record costs 22 bytes (5 header + 1 inner type + 16 tag).
	const tlsApplicationRecordOverhead = 44
	base := buf.Len() + tlsApplicationRecordOverhead
	// choosePaddedSize works on the padded record's minimum size, including
	// the padding header overhead; target is the final record size on the wire.
	target := choosePaddedSize(base + paddingHeaderOverhead)
	if target == 0 {
		return nil
	}
	valueLen := target - base - paddingHeaderOverhead
	if valueLen < 1 {
		return nil
	}
	req.Header.Set("X-Astra-Padding", strings.Repeat("x", valueLen))
	return nil
}
