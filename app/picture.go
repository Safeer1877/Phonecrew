package main

import (
	"cmp"
	"image"
	"image/color"
	"math"
	"slices"
)

// A picture is what a phone shows, made small and reduced to its outlines. Two
// of them tell whether phones show the same thing, how far one is scrolled from
// the other, and where a button is. That works on every screen, also on web
// pages and games whose buttons have no names, and in light and dark mode.
type picture struct {
	w, h  int
	edges []uint8
}

const (
	pictureWidth = 200 // about two points of a phone per pixel
	tileHeight   = 20  // pictures are compared in rows of this height
	plain        = 25  // a spread of outlines below this is an empty area
	alike        = 0.7 // from here two areas show the same thing, 1 is exactly the same
)

func newPicture(img image.Image) *picture {
	b := img.Bounds()
	p := &picture{w: pictureWidth, h: b.Dy() * pictureWidth / max(1, b.Dx())}
	gray := make([]int32, p.w*p.h)
	light := lightness(img)
	for y := range p.h {
		y0, y1 := b.Min.Y+y*b.Dy()/p.h, b.Min.Y+(y+1)*b.Dy()/p.h
		for x := range p.w {
			x0, x1 := b.Min.X+x*b.Dx()/p.w, b.Min.X+(x+1)*b.Dx()/p.w
			sum, n := int32(0), int32(0)
			for yy := y0; yy < max(y1, y0+1); yy++ {
				for xx := x0; xx < max(x1, x0+1); xx++ {
					sum += int32(light(xx, yy))
					n++
				}
			}
			gray[y*p.w+x] = sum / n
		}
	}
	p.edges = make([]uint8, len(gray))
	for y := 1; y < p.h-1; y++ {
		for x := 1; x < p.w-1; x++ {
			i := y*p.w + x
			p.edges[i] = uint8(min(255, abs(gray[i+1]-gray[i-1])+abs(gray[i+p.w]-gray[i-p.w])))
		}
	}
	return p
}

// lightness reads single pixels, quickly for the kinds that phones send.
func lightness(img image.Image) func(x, y int) uint8 {
	switch m := img.(type) {
	case *image.YCbCr:
		return func(x, y int) uint8 { return m.Y[m.YOffset(x, y)] }
	case *image.RGBA:
		return func(x, y int) uint8 {
			i := m.PixOffset(x, y)
			return uint8((299*int(m.Pix[i]) + 587*int(m.Pix[i+1]) + 114*int(m.Pix[i+2])) / 1000)
		}
	}
	return func(x, y int) uint8 { return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y }
}

// likeness compares the area r of p with the same area of q moved by dx and dy.
// It is 1 for the same, about 0 for something else, and -1 where p is empty or
// the area leaves q.
func (p *picture) likeness(r image.Rectangle, q *picture, dx, dy int) float64 {
	if to := r.Add(image.Pt(dx, dy)); to.Min.X < 0 || to.Min.Y < 0 || to.Max.X > q.w || to.Max.Y > q.h {
		return -1
	}
	var a, b, aa, bb, ab int
	for y := r.Min.Y; y < r.Max.Y; y++ {
		line := p.edges[y*p.w+r.Min.X : y*p.w+r.Max.X]
		other := q.edges[(y+dy)*q.w+r.Min.X+dx:][:len(line)]
		for i, v := range line {
			m, n := int(v), int(other[i])
			a, b, aa, bb, ab = a+m, b+n, aa+m*m, bb+n*n, ab+m*n
		}
	}
	n := float64(r.Dx() * r.Dy())
	va, vb := float64(aa)-float64(a)*float64(a)/n, float64(bb)-float64(b)*float64(b)/n
	if va < plain*n {
		return -1
	}
	if vb < plain*n {
		return 0
	}
	return (float64(ab) - float64(a)*float64(b)/n) / math.Sqrt(va*vb)
}

// still reports whether more than minShare of non-empty rows match at dy == 0,
// without searching scroll offsets. When exact is true, ok matches
// compare(q) returning moved == 0 && share > minShare.
func (p *picture) still(q *picture, minShare float64) (ok, exact bool) {
	rows, same := 0, 0
	for y := 0; y+tileHeight <= p.h; y += tileHeight {
		r := image.Rect(0, y, p.w, y+tileHeight)
		here := p.likeness(r, q, 0, 0)
		if here == -1 {
			continue
		}
		rows++
		if here > alike {
			same++
		}
	}
	if rows == 0 {
		return true, true
	}
	if float64(same)/float64(rows) <= minShare {
		return false, true
	}
	return true, rows-same < 2
}

// compare says how far q is scrolled from p, as a part of the screen's height,
// and how much of p is on q, from 0 to 1. Bars at the top and the bottom that
// stay where they are don't count as proof of the same place.
func (p *picture) compare(q *picture) (moved, share float64) {
	votes, best := map[int]int{}, 0
	var rows []int   // where the rows are that aren't empty
	var still []bool // and whether q has them at the same place
	n := float64(p.w * tileHeight)
	// Prefix sums over rows of q give each candidate window's b and bb in O(1).
	qSum := make([]int, q.h+1)
	qSq := make([]int, q.h+1)
	if q.w == p.w {
		for y := range q.h {
			s, sq := 0, 0
			for _, v := range q.edges[y*q.w : (y+1)*q.w] {
				if v != 0 {
					iv := int(v)
					s += iv
					sq += iv * iv
				}
			}
			qSum[y+1] = qSum[y] + s
			qSq[y+1] = qSq[y] + sq
		}
	}
	type edgePx struct {
		idx int
		val int
	}
	for y := 0; y+tileHeight <= p.h; y += tileHeight {
		r := image.Rect(0, y, p.w, y+tileHeight)
		here := p.likeness(r, q, 0, 0)
		if here == -1 {
			continue
		}
		rows = append(rows, y)
		if here > alike {
			votes[0]++
			still = append(still, true)
			continue
		}
		still = append(still, false)
		at, score := 0, alike
		if q.w != p.w {
			for dy := -y; dy <= q.h-y-tileHeight; dy++ {
				if s := p.likeness(r, q, 0, dy); s > score {
					at, score = dy, s
				}
			}
		} else {
			var a, aa int
			var nz []edgePx
			for ry := range tileHeight {
				line := p.edges[(y+ry)*p.w : (y+ry+1)*p.w]
				base := ry * p.w
				for rx, v := range line {
					if v != 0 {
						iv := int(v)
						a += iv
						aa += iv * iv
						nz = append(nz, edgePx{base + rx, iv})
					}
				}
			}
			va := float64(aa) - float64(a)*float64(a)/n
			sqrtVA := math.Sqrt(va)
			fa := float64(a) / n
			for dy := -y; dy <= q.h-y-tileHeight; dy++ {
				y0 := y + dy
				b := qSum[y0+tileHeight] - qSum[y0]
				bb := qSq[y0+tileHeight] - qSq[y0]
				vb := float64(bb) - float64(b)*float64(b)/n
				if vb < plain*n {
					continue
				}
				other := q.edges[y0*q.w:]
				ab := 0
				for _, px := range nz {
					ab += px.val * int(other[px.idx])
				}
				if s := (float64(ab) - fa*float64(b)) / (sqrtVA * math.Sqrt(vb)); s > score {
					at, score = dy, s
				}
			}
		}
		if score > alike {
			votes[at]++
		}
	}
	if len(rows) == 0 {
		return 0, 1
	}
	count := func(dy int) int { return votes[dy-1] + votes[dy] + votes[dy+1] }
	for dy := range votes {
		if n := count(dy); dy < -1 || dy > 1 {
			if c := count(best); best == 0 || n > c || n == c && votes[dy] > votes[best] {
				best = dy
			}
		}
	}
	if best == 0 {
		return 0, float64(votes[0]) / float64(len(rows))
	}
	// Between the bars nothing may have stayed.
	middle := still[max(0, slices.Index(still, false)):]
	for len(middle) > 0 && middle[len(middle)-1] {
		middle = middle[:len(middle)-1]
	}
	if count(best) < 2 || slices.Contains(middle, true) && votes[0] >= count(best) {
		return 0, float64(votes[0]) / float64(len(rows))
	}
	// Rows that were scrolled off q can't be expected there.
	expected := 0
	for i, y := range rows {
		if to := y + best; still[i] || to >= 0 && to+tileHeight <= q.h {
			expected++
		}
	}
	return float64(best) / float64(q.h), min(1, float64(votes[0]+count(best))/float64(expected))
}

// locate finds what p shows around a point on q. Of several equal places it
// takes the one closest to where it should be, which is the point moved by dy.
func (p *picture) locate(x, y, dy float64, q *picture) (float64, float64, bool) {
	px, py, want := int(x*float64(p.w)), int(y*float64(p.h)), int(dy*float64(p.h))
	around := func(w, h int) image.Rectangle {
		return image.Rect(px-w, py-h, px+w, py+h).Intersect(image.Rect(0, 0, p.w, p.h))
	}
	r, core := around(30, 14), around(18, 6) // a button, and the words on it
	for _, size := range [][2]int{{60, 26}, {99, 40}} {
		if p.likeness(r, p, 0, 0) == -1 { // an empty spot, so look at what surrounds it
			r = around(size[0], size[1])
		}
	}
	type spot struct {
		dx, dy int
		score  float64
	}
	var spots []spot
	best := 0.0
	for dy := -r.Min.Y; dy <= q.h-r.Max.Y; dy++ {
		for dx := -6; dx <= 6; dx += 2 {
			score := p.likeness(r, q, dx, dy)
			if score <= alike {
				continue
			}
			// Buttons look much the same but for their words.
			if words := p.likeness(core, q, dx, dy); words != -1 {
				score = min(score, words-.08)
			} else if score < .8 {
				continue
			}
			if score > alike {
				spots, best = append(spots, spot{dx, dy, score}), max(best, score)
			}
		}
	}
	spots = slices.DeleteFunc(spots, func(s spot) bool { return s.score < best-.04 })
	if len(spots) == 0 {
		return 0, 0, false
	}
	// Close to the right place the better likeness counts.
	off := func(s spot) float64 { return float64(max(0, abs(s.dy-want)-2)) - s.score }
	s := slices.MinFunc(spots, func(a, b spot) int { return cmp.Compare(off(a), off(b)) })
	return x + float64(s.dx)/float64(p.w), y + float64(s.dy)/float64(p.h), true
}
