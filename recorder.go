package idempotency

import (
	"bytes"
	"net/http"
)

// recorder passes writes through to the client while keeping a copy of the
// response so it can be stored.
type recorder struct {
	http.ResponseWriter
	status   int
	header   http.Header
	body     bytes.Buffer
	maxBody  int64
	overflow bool
	wrote    bool
}

func (rec *recorder) WriteHeader(code int) {
	if rec.wrote {
		return
	}
	// Informational responses such as 103 Early Hints may precede the final
	// response. Pass them through without treating them as the final status.
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		rec.ResponseWriter.WriteHeader(code)
		return
	}
	rec.wrote = true
	rec.status = code
	rec.header = rec.ResponseWriter.Header().Clone()
	rec.ResponseWriter.WriteHeader(code)
}

func (rec *recorder) Write(p []byte) (int, error) {
	if !rec.wrote {
		rec.WriteHeader(http.StatusOK)
	}
	if !rec.overflow {
		if int64(rec.body.Len()+len(p)) > rec.maxBody {
			rec.overflow = true
			rec.body.Reset()
		} else {
			rec.body.Write(p)
		}
	}
	return rec.ResponseWriter.Write(p)
}

// Flush supports streaming handlers.
func (rec *recorder) Flush() {
	if !rec.wrote {
		rec.WriteHeader(http.StatusOK)
	}
	if f, ok := rec.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (rec *recorder) Unwrap() http.ResponseWriter { return rec.ResponseWriter }

func (rec *recorder) response() Response {
	if !rec.wrote {
		rec.status = http.StatusOK
		rec.header = rec.ResponseWriter.Header().Clone()
	}
	rec.header.Del("Date")
	return Response{StatusCode: rec.status, Header: rec.header, Body: rec.body.Bytes()}
}
