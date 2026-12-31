package links

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"

	_ "image/jpeg" // uploads may be JPEG
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // and WebP (decode only)
)

/* ── the app's icon (shown on the pages people see when they tap or scan) ──
 *
 *   PUT    /api/projects/{id}/link-apps/{aid}/icon   admin   the image as the body, or a form with file
 *   POST   (the same, for forms)
 *   DELETE /api/projects/{id}/link-apps/{aid}/icon   admin
 *   GET    /api/projects/{id}/link-apps/{aid}/icon   viewer
 *   GET    /_pl/icon/{aid}                           anyone, on a link domain
 *
 * Nothing uploaded is ever served as sent: it is decoded, cropped square and drawn again as a
 * 256x256 PNG, so a file pretending to be a picture can't reach anyone.
 */

const (
	iconSize    = 256
	iconMaxIn   = 2 << 20 // 2 MB upload
	iconMinSide = 64
)

func (a *API) mountIcons(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/link-apps/{aid}/icon"
	mux.HandleFunc("PUT "+p, guard("admin", a.putIcon))
	mux.HandleFunc("POST "+p, guard("admin", a.putIcon))
	mux.HandleFunc("DELETE "+p, guard("admin", a.deleteIcon))
	mux.HandleFunc("GET "+p, guard("viewer", a.getIcon))
}

// cleanIcon turns an upload into our own 256x256 PNG, or says what is wrong with it
func cleanIcon(b []byte) ([]byte, string) {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, "That file is not a picture we can read. Send a PNG, JPEG or WebP."
	}
	r := img.Bounds()
	side := min(r.Dx(), r.Dy())
	if side < iconMinSide {
		return nil, "The icon is too small. Send one at least 64 by 64 pixels; 512 by 512 looks best."
	}
	x0, y0 := r.Min.X+(r.Dx()-side)/2, r.Min.Y+(r.Dy()-side)/2
	dst := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, image.Rect(x0, y0, x0+side, y0+side), draw.Src, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, "The icon could not be saved. Try again."
	}
	return out.Bytes(), ""
}

func (a *API) putIcon(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	var src io.Reader = r.Body
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		f, _, err := r.FormFile("file")
		if err != nil {
			send(w, 400, problem("invalid_icon", "Send the picture as the request body, or in a form field named file.", "file"))
			return
		}
		defer f.Close()
		src = f
	}
	b, err := io.ReadAll(io.LimitReader(src, iconMaxIn+1))
	if err != nil || len(b) == 0 {
		send(w, 400, problem("invalid_icon", "No picture arrived. Send a PNG, JPEG or WebP.", "file"))
		return
	}
	if len(b) > iconMaxIn {
		send(w, 400, problem("icon_too_big", "The icon is over 2 MB. Send a smaller one; 512 by 512 pixels is plenty.", "file"))
		return
	}
	icon, why := cleanIcon(b)
	if why != "" {
		send(w, 400, problem("invalid_icon", why, "file"))
		return
	}
	at := iso(now())
	if _, err := a.db().ExecContext(r.Context(), `UPDATE link_apps SET icon = ?, icon_at = ?, updated_at = ? WHERE id = ?`, icon, at, at, x.ID); err != nil {
		send(w, 500, problem("internal", "The icon could not be saved. Try again."))
		return
	}
	a.S.reloadApps(r.Context())
	x.IconAt = at
	send(w, 200, a.appOut(x))
}

func (a *API) deleteIcon(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	a.db().ExecContext(r.Context(), `UPDATE link_apps SET icon = NULL, icon_at = NULL, updated_at = ? WHERE id = ?`, iso(now()), x.ID)
	a.S.reloadApps(r.Context())
	x.IconAt = ""
	send(w, 200, a.appOut(x))
}

func (a *API) getIcon(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	a.S.serveIcon(w, r, x.ID)
}

// serveIcon writes the stored PNG (only ever one we drew)
func (s *Service) serveIcon(w http.ResponseWriter, r *http.Request, appID string) {
	var b []byte
	if s.db().QueryRowContext(r.Context(), `SELECT icon FROM link_apps WHERE id = ? AND deleted_at IS NULL AND icon IS NOT NULL`, appID).Scan(&b) != nil || len(b) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400") // the address carries ?v=, so a new icon is a new address
	w.Write(b)
}
