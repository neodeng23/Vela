package c115

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
)

const (
	rangeBlockSize   = 1 << 20  // 1 MiB per cached block (streaming reads)
	probeBlockSize   = 64 << 10 // 64 KiB blocks: header probes read little
	rangeCacheBlocks = 8
)

// RangeReader is a seekable io.ReadSeeker / io.ReaderAt over a 115 file,
// backed by HTTP Range requests against the resolved CDN URL.
//
// Concurrency: ReadAt is safe for concurrent use (the block cache is locked).
// Read and Seek mutate a shared read position and must not be used from
// multiple goroutines at once.
type RangeReader struct {
	c         *Client
	ctx       context.Context
	pickcode  string
	size      int64
	blockSize int64

	mu     sync.Mutex
	pos    int64
	blocks map[int64][]byte
	order  []int64
}

// NewRangeReader opens a RangeReader for pickcode using 1 MiB blocks.
func (c *Client) NewRangeReader(ctx context.Context, pickcode string) (*RangeReader, error) {
	return c.newRangeReader(ctx, pickcode, rangeBlockSize)
}

// NewSmallRangeReader is NewRangeReader with 64 KiB blocks. Header probes
// (mp4 moov / mkv EBML) touch a few hundred bytes, so 1 MiB blocks would
// download ~2 MiB per file for nothing.
func (c *Client) NewSmallRangeReader(ctx context.Context, pickcode string) (*RangeReader, error) {
	return c.newRangeReader(ctx, pickcode, probeBlockSize)
}

func (c *Client) newRangeReader(ctx context.Context, pickcode string, blockSize int64) (*RangeReader, error) {
	d, err := c.DirectURL(ctx, pickcode)
	if err != nil {
		return nil, err
	}
	size := d.Size
	if size <= 0 {
		e, err := c.GetFileByPickcode(ctx, pickcode)
		if err != nil {
			return nil, err
		}
		size = e.Size
	}
	if size <= 0 {
		return nil, newError(KindRequest, "115 file size unavailable")
	}
	return &RangeReader{
		c:         c,
		ctx:       ctx,
		pickcode:  pickcode,
		size:      size,
		blockSize: blockSize,
		blocks:    map[int64][]byte{},
	}, nil
}

// Size returns the file size in bytes.
func (r *RangeReader) Size() int64 { return r.size }

func (r *RangeReader) cacheGet(idx int64) ([]byte, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.blocks[idx]
	return b, ok
}

func (r *RangeReader) cachePut(idx int64, b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.blocks[idx]; !exists {
		r.order = append(r.order, idx)
	}
	r.blocks[idx] = b
	for len(r.order) > rangeCacheBlocks {
		old := r.order[0]
		r.order = r.order[1:]
		delete(r.blocks, old)
	}
}

func (r *RangeReader) block(idx int64) ([]byte, error) {
	if b, ok := r.cacheGet(idx); ok {
		return b, nil
	}
	start := idx * r.blockSize
	end := start + r.blockSize - 1
	if end >= r.size {
		end = r.size - 1
	}
	b, err := r.fetchRange(start, end)
	if err != nil {
		return nil, err
	}
	r.cachePut(idx, b)
	return b, nil
}

// fetchRange downloads [start, end] inclusive. On the first 401/403 the cached
// direct URL is dropped and the request is retried once with a fresh URL.
func (r *RangeReader) fetchRange(start, end int64) ([]byte, error) {
	want := end - start + 1
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		d, err := r.c.DirectURL(r.ctx, r.pickcode)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, d.URL, nil)
		if err != nil {
			return nil, newError(KindRequest, err.Error())
		}
		req.Header.Set("User-Agent", d.UserAgent)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
		resp, err := r.c.hc.Do(req)
		if err != nil {
			return nil, newError(KindRequest, "115 CDN read failed: "+err.Error())
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			lastErr = newError(KindAuth, "115 CDN rejected the direct url")
			r.c.InvalidateDirect(r.pickcode)
			continue
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			resp.Body.Close()
			return nil, newError(KindRequest, fmt.Sprintf("115 CDN read failed (HTTP %d)", resp.StatusCode))
		}
		if resp.StatusCode == http.StatusOK && start > 0 {
			// Server ignored Range: skip to the requested offset.
			if _, err := io.CopyN(io.Discard, resp.Body, start); err != nil {
				resp.Body.Close()
				return nil, newError(KindRequest, "115 CDN read failed while skipping")
			}
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, want))
		resp.Body.Close()
		if err != nil {
			return nil, newError(KindRequest, "115 CDN read failed: "+err.Error())
		}
		if int64(len(data)) < want {
			return nil, newError(KindRequest, "115 CDN returned truncated range")
		}
		return data, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, newError(KindRequest, "115 CDN read failed")
}

// ReadAt reads len(p) bytes starting at off.
func (r *RangeReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("c115: negative offset")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= r.size {
		return 0, io.EOF
	}
	limit := len(p)
	if rem := r.size - off; int64(limit) > rem {
		limit = int(rem)
	}
	total := 0
	for total < limit {
		blockIdx := (off + int64(total)) / r.blockSize
		inBlock := int((off + int64(total)) % r.blockSize)
		b, err := r.block(blockIdx)
		if err != nil {
			return total, err
		}
		n := copy(p[total:limit], b[inBlock:])
		if n == 0 {
			break
		}
		total += n
	}
	if total < len(p) {
		return total, io.EOF
	}
	return total, nil
}

// Read implements io.Reader using the current position.
func (r *RangeReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	off := r.pos
	r.mu.Unlock()
	n, err := r.ReadAt(p, off)
	r.mu.Lock()
	r.pos += int64(n)
	r.mu.Unlock()
	return n, err
}

// Seek implements io.Seeker.
func (r *RangeReader) Seek(offset int64, whence int) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.pos + offset
	case io.SeekEnd:
		next = r.size + offset
	default:
		return 0, fmt.Errorf("c115: invalid whence")
	}
	if next < 0 {
		return 0, fmt.Errorf("c115: negative position")
	}
	r.pos = next
	return next, nil
}

// Close releases resources (no-op; present so RangeReader can be an io.Closer).
func (r *RangeReader) Close() error { return nil }
