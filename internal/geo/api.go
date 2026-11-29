package geo

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
)

// Places answers where a country's known cities are, for the Map: GET /api/projects/{id}/geo/places?country=NG.
// City positions are public facts gathered from the city file, the same for every project.
func Places(db *sql.DB, guard func(role string, h http.HandlerFunc) http.HandlerFunc, mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects/{id}/geo/places", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		cc := strings.ToUpper(r.URL.Query().Get("country"))
		w.Header().Set("Content-Type", "application/json")
		if len(cc) != 2 {
			w.WriteHeader(400)
			w.Write([]byte(`{"code":"invalid_country","message":"Send a two-letter country."}`))
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT region, city, lat, lon FROM geo_places WHERE country = ? LIMIT 20000`, cc)
		if err != nil {
			w.WriteHeader(500)
			w.Write([]byte(`{"code":"internal","message":"Places could not be read."}`))
			return
		}
		defer rows.Close()
		type place struct {
			Region string  `json:"region"`
			City   string  `json:"city"`
			Lat    float64 `json:"lat"`
			Lon    float64 `json:"lon"`
		}
		out := []place{}
		for rows.Next() {
			var p place
			rows.Scan(&p.Region, &p.City, &p.Lat, &p.Lon)
			out = append(out, p)
		}
		w.Header().Set("Cache-Control", "private, max-age=300")
		json.NewEncoder(w).Encode(map[string]any{"places": out})
	}))
}
