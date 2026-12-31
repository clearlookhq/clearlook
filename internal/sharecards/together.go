package sharecards

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"strings"
	"time"
)

/* A set as one file: a zip of its pictures, or a PDF with one to a page, which is how LinkedIn takes
 * a carousel. The PDF is written here: a few objects round each page's own JPEG. */

// together sends every picture of a set at a size
func (s *Service) together(w http.ResponseWriter, r *http.Request) {
	c := s.mine(w, r)
	if c == nil {
		return
	}
	if len(c.Snap.Slides) == 0 {
		send(w, 404, problem("not_a_set", "That card is one picture.", ""))
		return
	}
	size, as := r.URL.Query().Get("size"), r.URL.Query().Get("as")
	if !has(Sizes, size) {
		size = c.Opt.Size
	}
	name := strings.TrimSuffix(strings.TrimSuffix(c.file(1), ".png"), ".jpg") + "-" + size
	var out bytes.Buffer
	kind := "application/zip"
	if as == "pdf" {
		kind = "application/pdf"
		var pages [][]byte
		for i := range c.Snap.Slides {
			b, err := s.Image(r.Context(), c, size, i+1)
			if err == nil {
				b, err = asJPEG(b)
			}
			if err != nil {
				fail(w, err)
				return
			}
			pages = append(pages, b)
		}
		z := sizes[size]
		writePDF(&out, pages, z.W, z.H)
	} else {
		as = "zip"
		z := zip.NewWriter(&out)
		for i := range c.Snap.Slides {
			b, err := s.Image(r.Context(), c, size, i+1)
			if err != nil {
				fail(w, err)
				return
			}
			_, ext, _ := strings.Cut(c.kind(i+1), "/")
			ext = strings.Replace(ext, "jpeg", "jpg", 1)
			// pictures don't get smaller in a zip
			f, err := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%s-%d.%s", name, i+1, ext), Method: zip.Store, Modified: c.CreatedAt.UTC().Truncate(time.Second)})
			if err == nil {
				_, err = f.Write(b)
			}
			if err != nil {
				fail(w, err)
				return
			}
		}
		if err := z.Close(); err != nil {
			fail(w, err)
			return
		}
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+"."+as+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(out.Len()))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(out.Bytes())
}

func asJPEG(b []byte) ([]byte, error) {
	if http.DetectContentType(b) == "image/jpeg" {
		return b, nil
	}
	m, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	// the encoder is quick with this kind of picture, and slow with one of few colours
	full := image.NewRGBA(m.Bounds())
	draw.Draw(full, full.Bounds(), m, m.Bounds().Min, draw.Src)
	var out bytes.Buffer
	err = jpeg.Encode(&out, full, &jpeg.Options{Quality: 92})
	return out.Bytes(), err
}

func writePDF(out *bytes.Buffer, pages [][]byte, w, h int) {
	var at []int
	obj := func(body string, stream []byte) {
		at = append(at, out.Len())
		fmt.Fprintf(out, "%d 0 obj\n", len(at))
		if stream == nil {
			fmt.Fprintf(out, "%s\nendobj\n", body)
			return
		}
		fmt.Fprintf(out, "<< %s /Length %d >>\nstream\n", body, len(stream))
		out.Write(stream)
		out.WriteString("\nendstream\nendobj\n")
	}
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>", nil)
	var kids []string
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 3+i*3))
	}
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pages), strings.Join(kids, " ")), nil)
	pw, ph := float64(w)*0.5, float64(h)*0.5 // half a point to a pixel: a page of about 19 by 24 cm
	for i, p := range pages {
		n := 3 + i*3
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %g %g] /Resources << /XObject << /P %d 0 R >> >> /Contents %d 0 R >>", pw, ph, n+2, n+1), nil)
		obj("", []byte(fmt.Sprintf("q %g 0 0 %g 0 0 cm /P Do Q", pw, ph)))
		obj(fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode", w, h), p)
	}
	x := out.Len()
	fmt.Fprintf(out, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, x)
}
