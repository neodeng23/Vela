package main

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Snapshot sync uses content-defined chunking on the cleaned vela.db file so
// only chunks the puller does not already have are transferred. Chunk
// boundaries are deterministic across platforms and independent of the
// previous snapshot layout (inserts/deletes only disturb nearby chunks).
const (
	syncChunkMin        = 4096
	syncChunkMax        = 65536
	syncChunkMask       = (1 << 13) - 1
	syncChunkHashBytes  = 16 // 128-bit truncated SHA-256, hex-encoded below
	syncChunkHashHexLen = syncChunkHashBytes * 2
	syncDBChunkPrefix   = "db-chunks/"
	syncBaselineName    = "sync-baseline.db"
)

// syncDBChunk is one ordered chunk of the cleaned snapshot database. Hash is
// the content key (also the tar entry suffix under db-chunks/), Len is the
// chunk's byte length.
type syncDBChunk struct {
	Hash string `json:"h"`
	Len  int    `json:"n"`
}

var syncGearTable [256]uint64

func init() {
	// Fixed splitmix64 table so the Mac backend and Windows puller chunk the
	// same bytes into identical boundaries.
	x := uint64(0x9E3779B97F4A7C15)
	for i := range syncGearTable {
		x += 0x9E3779B97F4A7C15
		z := x
		z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
		z = (z ^ (z >> 27)) * 0x94D049BB133111EB
		syncGearTable[i] = z ^ (z >> 31)
	}
}

func syncChunkHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:syncChunkHashBytes])
}

func validSyncChunkHash(s string) bool {
	if len(s) != syncChunkHashHexLen {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// scanSyncChunks splits r into content-defined chunks and calls fn for each
// one with its file offset, bytes (reused after fn returns) and content hash.
func scanSyncChunks(r io.Reader, fn func(off int64, data []byte, hash string) error) error {
	buf := make([]byte, 64*1024)
	cur := make([]byte, 0, syncChunkMax)
	var off int64
	var h uint64
	flush := func() error {
		ch := syncChunkHash(cur)
		if err := fn(off, cur, ch); err != nil {
			return err
		}
		off += int64(len(cur))
		cur = cur[:0]
		h = 0
		return nil
	}
	for {
		n, err := r.Read(buf)
		for i := 0; i < n; i++ {
			b := buf[i]
			cur = append(cur, b)
			h = (h << 1) + syncGearTable[b]
			if len(cur) >= syncChunkMin && (len(cur) >= syncChunkMax || h&syncChunkMask == 0) {
				if e := flush(); e != nil {
					return e
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if len(cur) > 0 {
		return flush()
	}
	return nil
}

// syncSnapshotChunks reads a cleaned snapshot file once and returns its
// ordered chunk list, each chunk's file offset, the whole-file SHA-256 and
// the file size.
func syncSnapshotChunks(path string) ([]syncDBChunk, []int64, string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, "", 0, err
	}
	defer f.Close()
	full := sha256.New()
	var chunks []syncDBChunk
	var offsets []int64
	var total int64
	if err := scanSyncChunks(io.TeeReader(f, full), func(off int64, data []byte, ch string) error {
		chunks = append(chunks, syncDBChunk{Hash: ch, Len: len(data)})
		offsets = append(offsets, off)
		total += int64(len(data))
		return nil
	}); err != nil {
		return nil, nil, "", 0, err
	}
	return chunks, offsets, hex.EncodeToString(full.Sum(nil)), total, nil
}

type syncChunkSpan struct {
	off int64
	n   int
}

// syncDBReconstructStats reports what a pull needed for its database.
type syncDBReconstructStats struct {
	TotalChunks      int
	DownloadedChunks int
	DownloadedBytes  int64
	ReusedChunks     int
}

// reconstructSyncDB rebuilds the new cleaned snapshot database from the
// downloaded archive's db-chunks/* entries plus chunks already present in the
// local baseline snapshot file. It verifies every chunk and the complete
// file's size + SHA-256 before succeeding, and removes outPath on failure.
func reconstructSyncDB(tarPath, outPath, baselinePath string, man syncManifest) (syncDBReconstructStats, error) {
	var st syncDBReconstructStats
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(outPath)
		}
	}()
	if man.DBChunks == nil {
		return st, errors.New("主后端版本太旧（清单里没有数据库分块信息），请先升级主后端再同步")
	}
	if man.DBSize <= 0 || man.DBSHA256 == "" {
		return st, errors.New("同步清单缺少数据库校验信息")
	}
	st.TotalChunks = len(man.DBChunks)

	base := map[string]syncChunkSpan{}
	var baseFile *os.File
	if baselinePath != "" {
		if f, err := os.Open(baselinePath); err == nil {
			scanErr := scanSyncChunks(f, func(off int64, data []byte, h string) error {
				if _, dup := base[h]; !dup {
					base[h] = syncChunkSpan{off: off, n: len(data)}
				}
				return nil
			})
			if scanErr != nil {
				_ = f.Close()
				base = map[string]syncChunkSpan{}
			} else {
				baseFile = f
				defer baseFile.Close()
			}
		}
	}

	// Download chunks into a temp blob file; the tar only contains chunks the
	// client's known-hash list said it lacked, but dedupe defensively.
	blob, err := os.CreateTemp(filepath.Dir(outPath), "sync-chunks-*.bin")
	if err != nil {
		return st, err
	}
	blobPath := blob.Name()
	defer func() {
		_ = blob.Close()
		_ = os.Remove(blobPath)
	}()
	downloaded := map[string]syncChunkSpan{}
	tf, err := os.Open(tarPath)
	if err != nil {
		return st, err
	}
	tr := tar.NewReader(tf)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = tf.Close()
			return st, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if !strings.HasPrefix(name, syncDBChunkPrefix) {
			continue
		}
		ch := strings.TrimPrefix(name, syncDBChunkPrefix)
		if !validSyncChunkHash(ch) {
			_ = tf.Close()
			return st, fmt.Errorf("同步归档包含非法数据库分块名 %q", hdr.Name)
		}
		if hdr.Size <= 0 || hdr.Size > syncChunkMax {
			_ = tf.Close()
			return st, fmt.Errorf("数据库分块大小异常：%d", hdr.Size)
		}
		data, err := io.ReadAll(io.LimitReader(tr, syncChunkMax+1))
		if err != nil {
			_ = tf.Close()
			return st, err
		}
		if len(data) == 0 || len(data) > syncChunkMax || syncChunkHash(data) != ch {
			_ = tf.Close()
			return st, fmt.Errorf("数据库分块校验失败：%s", ch)
		}
		if _, dup := downloaded[ch]; !dup {
			off, err := blob.Seek(0, io.SeekEnd)
			if err != nil {
				_ = tf.Close()
				return st, err
			}
			if _, err := blob.Write(data); err != nil {
				_ = tf.Close()
				return st, err
			}
			downloaded[ch] = syncChunkSpan{off: off, n: len(data)}
			st.DownloadedChunks++
			st.DownloadedBytes += int64(len(data))
		}
	}
	_ = tf.Close()

	out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return st, err
	}
	full := sha256.New()
	w := io.MultiWriter(out, full)
	closeOut := func() error { return out.Close() }
	readSpan := func(f *os.File, span syncChunkSpan, wantHash string, wantLen int) ([]byte, error) {
		if span.n != wantLen {
			return nil, fmt.Errorf("数据库分块长度不符：%s", wantHash)
		}
		buf := make([]byte, span.n)
		if _, err := f.ReadAt(buf, span.off); err != nil {
			return nil, err
		}
		if syncChunkHash(buf) != wantHash {
			return nil, fmt.Errorf("数据库分块校验失败：%s", wantHash)
		}
		return buf, nil
	}
	var written int64
	for _, ch := range man.DBChunks {
		if !validSyncChunkHash(ch.Hash) || ch.Len <= 0 || ch.Len > syncChunkMax {
			_ = closeOut()
			return st, fmt.Errorf("同步清单的数据库分块信息非法：%s", ch.Hash)
		}
		var buf []byte
		if span, ok := downloaded[ch.Hash]; ok {
			buf, err = readSpan(blob, span, ch.Hash, ch.Len)
		} else if span, ok := base[ch.Hash]; ok && baseFile != nil {
			buf, err = readSpan(baseFile, span, ch.Hash, ch.Len)
			if err == nil {
				st.ReusedChunks++
			}
		} else {
			_ = closeOut()
			return st, errors.New("数据库分块缺失，无法重组快照")
		}
		if err != nil {
			_ = closeOut()
			return st, err
		}
		if _, err := w.Write(buf); err != nil {
			_ = closeOut()
			return st, err
		}
		written += int64(len(buf))
	}
	if err := closeOut(); err != nil {
		return st, err
	}
	if written != man.DBSize {
		return st, fmt.Errorf("数据库重组后大小不符：%d != %d", written, man.DBSize)
	}
	if got := hex.EncodeToString(full.Sum(nil)); got != man.DBSHA256 {
		return st, fmt.Errorf("数据库重组后校验失败：%s", got)
	}
	ok = true
	return st, nil
}

// writeIncomingSyncArchive repackages the downloaded delta archive into the
// standard incoming tar consumed by importSyncArchive: manifest.json +
// folder-covers/* copied from srcTar, plus the reconstructed vela.db.
func writeIncomingSyncArchive(srcTarPath, dbPath, outPath string) error {
	out, err := os.Create(outPath)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(out)
	f, err := os.Open(srcTarPath)
	if err != nil {
		_ = out.Close()
		return err
	}
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = f.Close()
			_ = tw.Close()
			_ = out.Close()
			return err
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if strings.HasPrefix(name, syncDBChunkPrefix) || name == syncArchiveDB {
			continue
		}
		if name != syncArchiveManifest && !strings.HasPrefix(name, "folder-covers/") {
			continue
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = f.Close()
			_ = tw.Close()
			_ = out.Close()
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			_ = f.Close()
			_ = tw.Close()
			_ = out.Close()
			return err
		}
	}
	_ = f.Close()
	if err := writeTarFile(tw, dbPath, syncArchiveDB); err != nil {
		_ = tw.Close()
		_ = out.Close()
		return err
	}
	if err := tw.Close(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return nil
}
