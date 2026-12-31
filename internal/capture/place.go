package capture

import "net/http"

// Place is where a request came from, for other ingest paths (mobile apps): country, and the region
// and city when the server has a city file that agrees. The address itself is never returned.
func (h *Handler) Place(r *http.Request) (country, region, city string) {
	ip, country := h.where(r)
	if h.Geo != nil {
		if p := h.Geo.Place(ip); p.Country == country {
			h.rememberPlace(r.Context(), p)
			return country, p.Region, p.City
		}
	}
	return country, "", ""
}
