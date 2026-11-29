package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * SOURCE MAPS for the calm sample (Service.Clean)
 *
 *   The made-up site's errors point into three minified files.
 *   Before the sample sends a single error, a map for each file is
 *   uploaded for every release, through the same upload the app
 *   offers, so its stacks arrive readable: ProjectList.tsx line 10,
 *   with the source around it, instead of app-3f9c1a.js:1:48213.
 *   The sources are a few small files of the made-up app.
 * ───────────────────────────────────────────────────────── */

type mapPoint struct {
	col    int    // the error's column in the minified file (1-based, as Sentry sends it)
	source int    // which of the file's sources
	at     string // the text in that source the column comes from
	name   string
}

type sampleMap struct {
	file    string // as served: ~/assets/…
	sources []string
	content []string // nil: a library, shipped without its source
	points  []mapPoint
}

const projectListSrc = `import { useProjects } from '../data/projects'
import { ProjectRow } from './ProjectRow'

export function ProjectList({ teamId }: { teamId: string }) {
  const { data } = useProjects(teamId)
  const pinned = data?.pinned

  return (
    <ul className="project-list">
      {pinned.map((p) => (
        <ProjectRow key={p.id} project={p} pinned />
      ))}
      {data?.projects.map((p) => (
        <ProjectRow key={p.id} project={p} />
      ))}
    </ul>
  )
}
`

const tasksSrc = `import { http } from './http'
import type { Task } from '../types'

export async function saveTask(task: Task) {
  const res = await http.put(` + "`/api/tasks/${task.id}`" + `, task)
  if (res.status >= 500) throw new Error(` + "`Request failed with status code ${res.status}`" + `)
  return res.data as Task
}
`

const datesSrc = `import { format } from 'date-fns'

export function formatDue(due: string | null) {
  if (due === null) return 'No date'
  return format(new Date(due), 'd MMM')
}
`

var sampleMaps = []sampleMap{
	{
		file:    "~/assets/app-3f9c1a.js",
		sources: []string{"src/lib/dates.ts", "src/components/ProjectList.tsx", "src/api/tasks.ts"},
		content: []string{datesSrc, projectListSrc, tasksSrc},
		points: []mapPoint{
			{30451, 0, "format(new Date(due)", "formatDue"},
			{48213, 1, "pinned.map", "ProjectList"},
			{91120, 2, "throw new Error", "saveTask"},
		},
	},
	{
		file:    "~/assets/vendor-c0ffee.js",
		sources: []string{"node_modules/react-dom/cjs/react-dom-client.production.js"},
		points:  []mapPoint{{88213, 0, "", "renderWithHooks"}, {120441, 0, "", "commitRoot"}},
	},
	{
		file:    "~/assets/runtime-8a21.js",
		sources: []string{"webpack/runtime/jsonp chunk loading"},
		points:  []mapPoint{{2201, 0, "", "__webpack_require__.f.j"}},
	},
}

// body is the source map (version 3) of one file: one generated line, a segment per point
func (m sampleMap) body() []byte {
	type pos struct{ line, col int }
	where := func(p mapPoint, i int) pos {
		if m.content == nil || p.at == "" {
			return pos{300 + 600*i, 2} // a library line
		}
		for n, l := range strings.Split(m.content[p.source], "\n") {
			if c := strings.Index(l, p.at); c >= 0 {
				return pos{n, c}
			}
		}
		return pos{0, 0}
	}
	var names []string
	var seg []string
	prev := [5]int{}
	for i, p := range m.points {
		w := where(p, i)
		names = append(names, p.name)
		v := [5]int{p.col - 1, p.source, w.line, w.col, len(names) - 1}
		seg = append(seg, vlq(v[0]-prev[0])+vlq(v[1]-prev[1])+vlq(v[2]-prev[2])+vlq(v[3]-prev[3])+vlq(v[4]-prev[4]))
		prev = v
	}
	out := map[string]any{"version": 3, "file": m.file[strings.LastIndex(m.file, "/")+1:], "sources": m.sources, "names": names, "mappings": strings.Join(seg, ",")}
	if m.content != nil {
		out["sourcesContent"] = m.content
	}
	b, _ := json.Marshal(out)
	return b
}

// vlq is one number of a source map's mappings: base64 digits of 5 bits, sign in the lowest bit
func vlq(n int) string {
	const digits = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	v := n << 1
	if n < 0 {
		v = (-n << 1) | 1
	}
	var b strings.Builder
	for {
		d := v & 31
		v >>= 5
		if v > 0 {
			d |= 32
		}
		b.WriteByte(digits[d])
		if v == 0 {
			return b.String()
		}
	}
}

// uploadMaps sends every file's map for every release of the calm sample, as the person (cookie)
func (s *Service) uploadMaps(ctx context.Context, pid int64, cookie string, anchor time.Time) error {
	for _, r := range cleanReleases(anchor) {
		for _, m := range sampleMaps {
			var body bytes.Buffer
			w := multipart.NewWriter(&body)
			f, _ := w.CreateFormFile("map", m.file[strings.LastIndex(m.file, "/")+1:]+".map")
			f.Write(m.body())
			w.WriteField("release", r.v)
			w.WriteField("url", m.file)
			w.Close()
			req := httptest.NewRequestWithContext(ctx, "POST", fmt.Sprintf("/api/projects/%d/sourcemaps", pid), &body)
			req.Header.Set("Cookie", cookie)
			req.Header.Set("Content-Type", w.FormDataContentType())
			req.Header.Set("Sec-Fetch-Site", "same-origin")
			if s.BaseURL != "" {
				req.Header.Set("Origin", s.BaseURL)
			}
			rec := httptest.NewRecorder()
			s.Handler.ServeHTTP(rec, req)
			if rec.Code >= 300 {
				return fmt.Errorf("source map %s for %s answered %d: %s", m.file, r.v, rec.Code, rec.Body.String())
			}
		}
	}
	return nil
}
