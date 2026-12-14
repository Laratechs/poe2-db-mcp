package tree

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// LinkVersion is the share-link format poe2db writes for tree 1.0
// (its script's CurrentVersion when the data has no constants block).
const LinkVersion = 7

// Link is a decoded poe2db passive tree share link: the last path segment
// of https://poe2db.tw/us/passive-skill-tree/<link>.
//
// The bytes are big-endian: int32 version, int8 class index, int8
// ascendancy | descendancy<<2, then for version 7 and later an int16 node
// count and per node an int16 hash and int16 flags. Flag bit 0 means an
// int8 weapon set number (1 or 2) follows; bit 1 means an int16 follows.
type Link struct {
	Version     int         `json:"version"`
	Class       int         `json:"class"`      // index into the tree's classes
	Ascendancy  int         `json:"ascendancy"` // 1-based index into the class's ascendancies; 0 for none
	Descendancy int         `json:"descendancy,omitempty"`
	Nodes       []int       `json:"nodes"`
	WeaponSet   map[int]int `json:"weapon_set,omitempty"` // node → weapon set 1 or 2
}

// IsLink reports whether s looks like a share link rather than a node name.
func IsLink(s string) bool {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "passive-skill-tree/") {
		return true
	}
	if len(s) < 10 || strings.ContainsAny(s, " '") {
		return false
	}
	// A link starts with a small int32 version: three zero bytes.
	b, err := decodeSegment(s)
	return err == nil && len(b) >= 6 && b[0] == 0 && b[1] == 0 && b[2] == 0
}

func decodeSegment(s string) ([]byte, error) {
	s = strings.TrimRight(s, "=")
	s = strings.NewReplacer("+", "-", "/", "_").Replace(s)
	return base64.RawURLEncoding.DecodeString(s)
}

// DecodeLink reads a share link, given whole or as its last path segment.
func DecodeLink(s string) (Link, error) {
	s = strings.TrimSpace(s)
	if u, err := url.Parse(s); err == nil && u.Path != "" && strings.Contains(s, "/") {
		s = u.Path
	}
	s = strings.TrimRight(s, "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	if s == "" || s == "passive-skill-tree" {
		return Link{}, errors.New("the link has no build in it: copy the URL after allocating nodes on the tree page")
	}
	raw, err := decodeSegment(s)
	if err != nil {
		return Link{}, fmt.Errorf("not a poe2db tree link: %w", err)
	}
	r := reader{b: raw}
	l := Link{Version: int(r.u32())}
	if l.Version > 10 || r.short {
		return Link{}, fmt.Errorf("not a poe2db tree link (version %d)", l.Version)
	}
	l.Class = int(r.u8())
	asc := r.u8()
	l.Ascendancy, l.Descendancy = int(asc&3), int(asc>>2)
	switch {
	case l.Version >= 7:
		n := int(r.u16())
		for range n {
			id, flags := int(r.u16()), r.u16()
			l.Nodes = append(l.Nodes, id)
			if flags&1 != 0 {
				if l.WeaponSet == nil {
					l.WeaponSet = map[int]int{}
				}
				l.WeaponSet[id] = int(r.u8())
			}
			if flags&2 != 0 {
				r.u16()
			}
		}
	case l.Version >= 5:
		for range int(r.u8()) {
			l.Nodes = append(l.Nodes, int(r.u16()))
		}
	case l.Version == 4:
		for len(r.b)-r.off >= 2 {
			l.Nodes = append(l.Nodes, int(r.u16()))
		}
	default:
		return Link{}, fmt.Errorf("tree link version %d is too old to read", l.Version)
	}
	if r.short {
		return Link{}, errors.New("the tree link is truncated")
	}
	return l, nil
}

// Encode writes l in the version 7 format, with weapon sets.
func (l Link) Encode() string {
	b := binary.BigEndian.AppendUint32(nil, uint32(LinkVersion))
	b = append(b, byte(l.Class), byte(l.Ascendancy|l.Descendancy<<2))
	b = binary.BigEndian.AppendUint16(b, uint16(len(l.Nodes)))
	for _, id := range l.Nodes {
		b = binary.BigEndian.AppendUint16(b, uint16(id))
		if ws := l.WeaponSet[id]; ws > 0 {
			b = binary.BigEndian.AppendUint16(b, 1)
			b = append(b, byte(ws))
		} else {
			b = binary.BigEndian.AppendUint16(b, 0)
		}
	}
	return base64.URLEncoding.EncodeToString(b)
}

// URL is the share link on the live site.
func (l Link) URL() string { return PageURL + l.Encode() }

type reader struct {
	b     []byte
	off   int
	short bool
}

func (r *reader) take(n int) []byte {
	if r.off+n > len(r.b) {
		r.short = true
		r.off = len(r.b)
		return make([]byte, n)
	}
	p := r.b[r.off : r.off+n]
	r.off += n
	return p
}

func (r *reader) u8() uint8   { return r.take(1)[0] }
func (r *reader) u16() uint16 { return binary.BigEndian.Uint16(r.take(2)) }
func (r *reader) u32() uint32 { return binary.BigEndian.Uint32(r.take(4)) }

// BuildFromLink turns a decoded link into a build on g. IDs the tree does
// not have are returned as unknown.
func (g *Graph) BuildFromLink(l Link) (*Build, []int, error) {
	if l.Class < 0 || l.Class >= len(g.Classes) {
		return nil, nil, fmt.Errorf("the link names class %d, but tree %s has %d classes", l.Class, g.Version, len(g.Classes))
	}
	c := g.Classes[l.Class]
	b := &Build{Class: c, Allocated: map[int]bool{}}
	// The site writes the ascendancy's 1-based position in the class's
	// list (placeholders included) into the whole byte. Tree 1.0 has no
	// alternate ascendancies, so a "descendancy" is that position
	// overflowing two bits: Abyssal Lich, the Witch's fourth, is 4.
	if slot := l.Ascendancy | l.Descendancy<<2; slot > 0 {
		for _, a := range c.Ascendancies {
			if a.Slot == slot {
				b.Ascendancy = a
			}
		}
		if b.Ascendancy == nil {
			return nil, nil, fmt.Errorf("the link names ascendancy %d of the %s, which tree %s does not have", slot, c.Name, g.Version)
		}
	}
	var unknown []int
	for _, id := range l.Nodes {
		n := g.Nodes[id]
		if n == nil {
			unknown = append(unknown, id)
			continue
		}
		if n.Kind == ClassStart || n.Kind == AscendancyStart {
			continue
		}
		b.Allocated[id] = true
	}
	return b, unknown, nil
}

// Link encodes a build as a share link.
func (g *Graph) Link(b *Build, nodes []int) Link {
	l := Link{Version: LinkVersion, Nodes: nodes}
	if b.Class != nil {
		l.Class = b.Class.Index
	}
	if b.Ascendancy != nil {
		l.Ascendancy, l.Descendancy = b.Ascendancy.Slot&3, b.Ascendancy.Slot>>2
	}
	return l
}
