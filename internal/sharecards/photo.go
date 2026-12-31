package sharecards

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

/* The owner's own photo behind a card. It is drawn again and written as a new JPEG, so the place
 * and the phone a camera writes into a file never reach us or the card. The site keeps it only as
 * long as a card uses it. */

const (
	photoMost = 6 << 20
	photoEdge = 1920
)

// photo reads one; nil when the card has none, or it went
func (s *Service) photo(ctx context.Context, project int64, id string) (image.Image, *Photo) {
	if id == "" {
		return nil, nil
	}
	var b []byte
	p := &Photo{Href: fmt.Sprintf("/api/projects/%d/share-photos/%s", project, id)}
	if s.DB.QueryRowContext(ctx, `SELECT jpeg, lum FROM share_photos WHERE id = ? AND project_id = ?`, id, project).Scan(&b, &p.Lum) != nil {
		return nil, nil
	}
	m, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, nil
	}
	return m, p
}

// about is a photo without its pixels, for laying a card out
func (s *Service) about(ctx context.Context, project int64, id string) *Photo {
	if id == "" {
		return nil
	}
	p := &Photo{Href: fmt.Sprintf("/api/projects/%d/share-photos/%s", project, id)}
	if s.DB.QueryRowContext(ctx, `SELECT lum FROM share_photos WHERE id = ? AND project_id = ?`, id, project).Scan(&p.Lum) != nil {
		return nil
	}
	return p
}

func (s *Service) addPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	bad := func(code, msg string) { send(w, 400, problem(code, msg, "photo")) }
	if !s.makes.Allow(fmt.Sprintf("photo %d", pid(r)), 20) {
		send(w, 429, problem("too_many", "That is a lot of photos at once. Wait a minute.", "photo"))
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, photoMost+1))
	if err != nil || len(b) > photoMost {
		bad("photo_big", "That photo is over 6 MB. Pick a smaller one.")
		return
	}
	// its size is read before its pixels: a small file can unpack into an enormous picture
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		bad("photo_kind", "That file could not be read as a photo. Use a JPEG, PNG or WebP.")
		return
	}
	if cfg.Width < 400 || cfg.Height < 400 {
		bad("photo_small", "That photo is too small for a card. Use one at least 400 pixels each way.")
		return
	}
	if cfg.Width*cfg.Height > 20_000_000 {
		bad("photo_big", "That photo is too large to open. Pick a smaller one.")
		return
	}
	select { // one at a time with the pictures: the same small server
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return
	}
	out, lum, err := redraw(b)
	<-s.slots
	if err != nil {
		bad("photo_kind", "That file could not be read as a photo. Use a JPEG, PNG or WebP.")
		return
	}
	id := "pho_" + strings.ToLower(random(16))
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO share_photos (id, project_id, jpeg, lum, created_at) VALUES (?,?,?,?,?)`, id, pid(r), out, lum, s.now().UTC().Format(time.RFC3339)); err != nil {
		fail(w, err)
		return
	}
	s.sweepPhotos(ctx, pid(r))
	send(w, 201, map[string]string{"id": id, "url": fmt.Sprintf("/api/projects/%d/share-photos/%s", pid(r), id)})
}

// sweepPhotos drops photos tried in the editor and left: a day old, and on no live card
func (s *Service) sweepPhotos(ctx context.Context, project int64) {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM share_photos WHERE project_id = ?1 AND created_at < ?2 AND id NOT IN (
		SELECT json_extract(options_json, '$.photo') FROM share_cards WHERE project_id = ?1 AND revoked_at IS NULL AND json_extract(options_json, '$.photo') IS NOT NULL)`,
		project, s.now().UTC().Add(-24*time.Hour).Format(time.RFC3339)); err != nil {
		slog.Warn("share card: old photos not cleared", "err", err)
	}
}

func (s *Service) showPhoto(w http.ResponseWriter, r *http.Request) {
	var b []byte
	err := s.DB.QueryRowContext(r.Context(), `SELECT jpeg FROM share_photos WHERE id = ? AND project_id = ?`, r.PathValue("photo"), pid(r)).Scan(&b)
	if err == sql.ErrNoRows {
		send(w, 404, problem("not_found", "That photo is not here any more.", ""))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(b)
}

// redraw makes the photo no bigger than a card needs, and measures how bright it gets
func redraw(b []byte) ([]byte, float64, error) {
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, 0, err
	}
	d := src.Bounds()
	k := math.Min(1, photoEdge/math.Max(float64(d.Dx()), float64(d.Dy())))
	dst := image.NewRGBA(image.Rect(0, 0, int(float64(d.Dx())*k), int(float64(d.Dy())*k)))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src) // a see-through PNG lies on white
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, d, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 86}); err != nil {
		return nil, 0, err
	}
	return out.Bytes(), brightest(dst), nil
}

// brightest is the light of a photo's brightest twentieth, in squares the size of a letter's stroke
func brightest(m *image.RGBA) float64 {
	const n = 48
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	small := image.NewRGBA(image.Rect(0, 0, n, n))
	xdraw.ApproxBiLinear.Scale(small, small.Bounds(), m, image.Rect(0, 0, w, h), draw.Src, nil)
	var l []float64
	for i := 0; i < len(small.Pix); i += 4 {
		l = append(l, luminance(fmt.Sprintf("#%02x%02x%02x", small.Pix[i], small.Pix[i+1], small.Pix[i+2])))
	}
	sort.Float64s(l)
	return l[len(l)*95/100]
}
