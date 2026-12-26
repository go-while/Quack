package main

import (
	"crypto/sha256"
	"image"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/draw"
)

const avatarSize = 18

type avatarAuthor struct{ name, email string }
type avatarBadge struct {
	email, initials string
	color           int
}

func makeAvatarBadge(name, email string) avatarBadge {
	email = strings.ToLower(strings.TrimSpace(email))
	seed := email
	if seed == "" {
		seed = strings.ToLower(strings.TrimSpace(name))
	}
	if strings.TrimSpace(name) == "" {
		name, _, _ = strings.Cut(email, "@")
		if _, login, ok := strings.Cut(name, "+"); ok && noreplyAddress.MatchString(email) {
			name = login
		}
	}
	parts := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	initials := "?"
	if len(parts) > 0 {
		first, _ := utf8.DecodeRuneInString(parts[0])
		initials = string(unicode.ToUpper(first))
		if len(parts) > 1 {
			last, _ := utf8.DecodeRuneInString(parts[len(parts)-1])
			initials += string(unicode.ToUpper(last))
		}
	}
	return avatarBadge{email, initials, int(sha256.Sum256([]byte(seed))[0]) % 6}
}

type avatarTile struct {
	img  *image.NRGBA
	size int
}

func circleAvatar(img *image.NRGBA, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	for i, alpha := range diskMaskSize(size, false).Pix {
		dst.Pix[i*4+3] = byte(uint16(dst.Pix[i*4+3]) * uint16(alpha) / 255)
	}
	return dst
}

// Both representations occupy the same fixed slot. Atlas invalidation
// discards only the GPU coordinates, not the decoded thumbnails.
func (a *app) drawAvatar(x, mid, height int, name, email, id string) int {
	if a.prefs.GitAvatars == avatarOff || id == "" || height < 12 {
		return x
	}
	// Leave two pixels above and below, keeping initials legible in short blame rows.
	size := clamp(height-4, 10, avatarSize) &^ 1
	next := x + size + 5
	if mid+size/2 <= a.clip.y || mid-size/2 >= a.clip.y+a.clip.h || x >= a.clip.x+a.clip.w {
		return next
	}
	key := avatarAuthor{name, email}
	badge, ok := a.avatars.badges[key]
	if !ok {
		if a.avatars.badges == nil || len(a.avatars.badges) >= 512 {
			a.avatars.badges = make(map[avatarAuthor]avatarBadge)
		}
		badge = makeAvatarBadge(name, email)
		a.avatars.badges[key] = badge
	}
	if a.prefs.GitAvatars == avatarRemote && a.remote == nil && a.clearingCaches == nil {
		if img := a.avatars.lookup(a.root, badge.email, id); img != nil {
			tile := avatarTile{img, a.px(size)}
			b := a.avatarTiles[tile]
			if b.w == 0 {
				if a.avatarTiles == nil {
					a.avatarTiles = make(map[avatarTile]box)
				}
				b = a.cacheRGBA(circleAvatar(img, tile.size))
				a.avatarTiles[tile] = b
			}
			a.emit(a.drawX(x), a.drawY(mid)-b.h/2, b.w, b.h, b.x, b.y, a.fg)
			return next
		}
	}
	bg := a.pane.mix(a.laneColor(badge.color), 85)
	a.rounded(box{x, mid - size/2, size, size}, size/2, bg)
	f := &a.avatarFace
	if f.Face == nil {
		*f = newFace(a.systemFonts.sans, a.px(10))
	}
	s := badge.initials
	w := a.width(f, s)
	if w > size-2 {
		_, n := utf8.DecodeRuneInString(s)
		s = s[:n]
		w = a.width(f, s)
	}
	a.label(f, x+(size-w+1)/2, mid+4, s, a.fg)
	return next
}
