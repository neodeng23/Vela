// Package cache defines Vela's read-through block-cache contract for 115
// media content.
//
// The implementation is deliberately deferred: the playback relay (dev-plan
// step 7) and the remux/transcode input path (step 8) will read through
// Store once a cache root is configured. Until then callers pass a nil Store
// and read the upstream reader directly — no cache code exists yet.
//
// Agreed behaviour (HSkills/projects/vela/11-cross-cutting.md §2.5):
//   - content-addressed by the 115 file SHA1 + size (Key)
//   - 4 MiB aligned blocks; sparse file per content plus a block bitmap
//   - read-through only: nothing is fetched beyond bytes a playback or
//     transcode is already asking for, at most one block of sequential
//     read-ahead while a client connection is alive
//   - LRU whole-file eviction; unplugged disk or IO errors degrade to
//     pass-through and never fail playback
package cache

import "io"

// Key identifies cached content. SHA1 and Size come from the 115 file entry;
// a renamed file or another pickcode with the same bytes maps to the same Key.
type Key struct {
	SHA1 string
	Size int64
}

// Content is the random-access handle callers read through: the relay serves
// HTTP Range from it and the transcode/remux input reads it. *c115.RangeReader
// and future cache implementations satisfy it.
type Content interface {
	io.ReaderAt
	Size() int64
}

// Store is the read-through block cache. Callers must accept a nil Store and
// fall back to the upstream reader as-is.
type Store interface {
	// Open returns a Content for key. Reads of blocks not yet on disk are
	// served from upstream and persisted; cache failures degrade to
	// upstream pass-through instead of returning an error.
	Open(key Key, upstream io.ReaderAt) Content

	// Drop removes all cached blocks for key (115 file deleted, or its SHA1
	// changed during scan reconciliation).
	Drop(key Key) error
}
