//go:build !android

package linux

import (
	"math"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// tileNeighbor identifies the runs on either side of a tile. Cairo may
// antialias a neighbouring glyph one pixel into this tile, so tiles with the
// same run but different neighbours are not interchangeable.
type tileNeighbor struct {
	present bool
	hash    uint64
}

// tilePlanEntry is one run's tile key and left column, planned before drawing
// so the line can decide whether every run may skip Cairo.
type tilePlanEntry struct {
	key   tileKey
	x     int
	valid bool
}

// tileRun is the per-run geometry and style the tile key needs, filled once per
// line so a neighbour's signature can be computed without walking the text again.
type tileRun struct {
	piece              string
	run                gfx.TextRun
	left, span         float64
	ownedFrom, ownedTo int
	weight             int32
}

func hashString(h uint64, value string) uint64 {
	for i := 0; i < len(value); i++ {
		h ^= uint64(value[i])
		h *= 1099511628211
	}
	return h
}

func hashInt(h uint64, value int64) uint64 {
	h ^= uint64(value)
	return h * 1099511628211
}

func hashFloat(h uint64, value float64) uint64 { return hashInt(h, int64(math.Float64bits(value))) }

// neighborKey hashes everything about a neighbour that can change how its
// glyphs composite inside this tile: text, style, colour and placement
// relative to the tile's left column.
func neighborKey(run tileRun, skip, from int, family string, size float32, lcd bool) tileNeighbor {
	h := uint64(14695981039346656037)
	h = hashString(h, family)
	h = hashFloat(h, float64(size))
	h = hashString(h, run.piece)
	h = hashFloat(h, run.left-float64(skip+from))
	h = hashFloat(h, run.span)
	h = hashInt(h, int64(run.run.Cells))
	h = hashInt(h, int64(run.weight))
	h = hashInt(h, int64(run.ownedFrom-skip-from))
	h = hashInt(h, int64(run.ownedTo-skip-from))
	if run.run.Italic {
		h = hashInt(h, 1)
	}
	if run.run.Ligatures {
		h = hashInt(h, 2)
	}
	if !lcd {
		h = hashFloat(h, float64(run.run.Color.Red))
		h = hashFloat(h, float64(run.run.Color.Green))
		h = hashFloat(h, float64(run.run.Color.Blue))
		h = hashFloat(h, float64(run.run.Color.Alpha))
	}
	return tileNeighbor{present: true, hash: h}
}

// GridOwner gives each run exclusive columns. Preserve small runs across line
// breaks, including their exact fractional origin and any clipped overhang.
type tileKey struct {
	family, value           string
	fonts                   fontSettings
	size                    float32
	color                   gfx.Color
	weight                  int32
	italic, ligatures       bool
	origin, span            float64
	clipFrom, clipTo        int
	prev, next              tileNeighbor
	width, height, baseline int
	lcd                     bool
}

type gridTile struct {
	key    tileKey
	x      int
	pixels []byte
}

type gridTiles struct {
	entries map[tileKey][]byte
	bytes   int
	pending []gridTile
}

// has reports whether the tile for key is already captured.
func (c *gridTiles) has(key tileKey) bool {
	_, ok := c.entries[key]
	return ok
}

// queue records a run to copy (hit) or capture (miss) when Cairo flushes.
func (c *gridTiles) queue(key tileKey, x int) {
	c.pending = append(c.pending, gridTile{key, x, c.entries[key]})
}

// Wait for Cairo to flush before touching the surface, even on cache hits.
func (c *gridTiles) finish(dst []byte, stride int) {
	for _, t := range c.pending {
		k := t.key
		row := k.width * 4
		start := t.x * 4
		if t.pixels != nil {
			for y := 0; y < k.height; y++ {
				copy(dst[start+y*stride:], t.pixels[y*row:(y+1)*row])
			}
			continue
		}
		if c.entries[k] != nil {
			continue
		}
		if c.entries == nil || len(c.entries) >= 4096 || c.bytes+row*k.height > 8<<20 {
			c.entries = make(map[tileKey][]byte)
			c.bytes = 0
		}
		pixels := make([]byte, row*k.height)
		for y := 0; y < k.height; y++ {
			at := start + y*stride
			copy(pixels[y*row:], dst[at:at+row])
		}
		k.value = strings.Clone(k.value)
		c.entries[k] = pixels
		c.bytes += len(pixels)
	}
}

func (c *gridTiles) resetPending() {
	clear(c.pending)
	c.pending = c.pending[:0]
}

func cacheableGrid(runs []gfx.TextRun, height int) bool {
	if len(runs) < 2 || height > 128 {
		return false
	}
	var end int64
	for _, r := range runs {
		// Decorations extend outside the clip, so they cannot be part of a tile.
		if r.Underline || r.Strike || r.Cells <= 0 || int64(r.Column) < end {
			return false
		}
		end = int64(r.Column) + int64(r.Cells)
	}
	return true
}
