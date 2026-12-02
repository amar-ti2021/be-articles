package seedgen

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"io"
	"sync"
	"time"
)

const tsFormat = "2006-01-02 15:04:05.000000+00"

// WriteAuthors menulis tabel authors sebagai CSV (id,name) tanpa header.
func (p *Plan) WriteAuthors(w io.Writer) error {
	cw := csv.NewWriter(w)
	for _, a := range p.Authors {
		if err := cw.Write([]string{a.ID, a.Name}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ArticleColumns adalah urutan kolom keluaran WriteArticles.
const ArticleColumns = "id, author_id, title, body, created_at, updated_at"

func (r Row) record() []string {
	return []string{r.ID, r.AuthorID, r.Title, r.Body, r.Created.Format(tsFormat), r.Updated.Format(tsFormat)}
}

// WriteArticles menulis artikel sebagai CSV tanpa header, terurut menurut created_at, memakai beberapa worker.
// Keluaran tidak bergantung pada jumlah worker. progress (opsional) dipanggil dengan jumlah baris yang sudah ditulis.
func (p *Plan) WriteArticles(w io.Writer, workers int, progress func(done int)) error {
	if workers < 1 {
		workers = 1
	}
	const chunkSize = 400
	type chunk struct {
		lo, hi int
		out    chan []byte
	}
	queue := make(chan chunk, workers*3) // urutan penulisan
	jobs := make(chan chunk, workers*3)  // pekerjaan untuk worker

	var wg sync.WaitGroup
	for k := 0; k < workers; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g := NewGen(p)
			for c := range jobs {
				var buf byteBuffer
				cw := csv.NewWriter(&buf)
				for i := c.lo; i < c.hi; i++ {
					_ = cw.Write(g.Row(i).record())
				}
				cw.Flush()
				c.out <- buf.b
			}
		}()
	}
	go func() {
		for lo := 0; lo < len(p.rows); lo += chunkSize {
			hi := lo + chunkSize
			if hi > len(p.rows) {
				hi = len(p.rows)
			}
			c := chunk{lo, hi, make(chan []byte, 1)}
			queue <- c
			jobs <- c
		}
		close(queue)
		close(jobs)
	}()

	bw := bufio.NewWriterSize(w, 1<<20)
	done := 0
	var werr error
	for c := range queue {
		b := <-c.out
		if werr == nil {
			if _, err := bw.Write(b); err != nil {
				werr = err
			}
		}
		done += c.hi - c.lo
		if progress != nil {
			progress(done)
		}
	}
	wg.Wait()
	if werr != nil {
		return werr
	}
	return bw.Flush()
}

type byteBuffer struct{ b []byte }

func (b *byteBuffer) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }

// Manifest menjelaskan isi data: parameter, author khusus, dan probe beserta jumlah sebenarnya yang disisipkan.
type Manifest struct {
	Articles   int              `json:"articles"`
	Seed       uint64           `json:"seed"`
	Start      time.Time        `json:"timeline_start"`
	End        time.Time        `json:"timeline_end"`
	Authors    int              `json:"authors_total"`
	Special    []ManifestAuthor `json:"special_authors"`
	Groups     []ManifestGroup  `json:"same_name_groups"`
	Probes     []ManifestProbe  `json:"probes"`
	BatchTimes []time.Time      `json:"bulk_import_created_at"`
}

type ManifestAuthor struct {
	Kind, Name string
	ID         string `json:"id"`
	Articles   int    `json:"articles"`
}

type ManifestGroup struct {
	NormalizedName string `json:"normalized_name"`
	Authors        int    `json:"authors"`
	Articles       int    `json:"articles"`
}

type ManifestProbe struct {
	Token  string `json:"token"`
	Class  string `json:"class"`
	Note   string `json:"note"`
	Docs   int    `json:"docs_injected"`
	Window string `json:"window"`
}

// normalizeName meniru normalize_author_name di database (huruf kecil ASCII, spasi dilebur). Hanya untuk ringkasan
// manifest; database tetap satu-satunya sumber aturan.
func normalizeName(s string) string {
	var out []byte
	space := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			space = true
			continue
		}
		if space && len(out) > 0 {
			out = append(out, ' ')
		}
		space = false
		if c >= 'A' && c <= 'Z' {
			c += 32
		}
		out = append(out, c)
	}
	return string(out)
}

// Manifest menyusun ringkasan data.
func (p *Plan) Manifest() Manifest {
	m := Manifest{Articles: len(p.rows), Seed: p.Cfg.Seed, Start: p.Cfg.Start, End: p.Cfg.End, Authors: len(p.Authors), BatchTimes: p.Batches}
	byName := map[string]*ManifestGroup{}
	for _, a := range p.Authors {
		switch a.Kind {
		case KindBig, KindTwin, KindP1, KindP50, KindP500, KindP5000:
			m.Special = append(m.Special, ManifestAuthor{Kind: a.Kind, Name: a.Name, ID: a.ID, Articles: a.Articles})
		}
		g := byName[normalizeName(a.Name)]
		if g == nil {
			g = &ManifestGroup{NormalizedName: normalizeName(a.Name)}
			byName[g.NormalizedName] = g
		}
		g.Authors++
		g.Articles += a.Articles
	}
	for _, g := range byName {
		if g.Authors >= 3 {
			m.Groups = append(m.Groups, *g)
		}
	}
	sortGroups(m.Groups)
	for _, pr := range p.Probes {
		w := "seluruh waktu"
		if pr.From > 0 || pr.To < 1 {
			from := p.Cfg.Start.Add(time.Duration(pr.From * float64(p.Cfg.End.Sub(p.Cfg.Start))))
			to := p.Cfg.Start.Add(time.Duration(pr.To * float64(p.Cfg.End.Sub(p.Cfg.Start))))
			w = from.Format("2006-01-02") + " s.d. " + to.Format("2006-01-02")
		}
		if pr.Trend {
			w = "seluruh waktu, peluang ~ waktu^3"
		}
		if pr.Author != "" {
			w += "; author: " + pr.Author
		}
		m.Probes = append(m.Probes, ManifestProbe{Token: pr.Token, Class: pr.Class, Note: pr.Note, Docs: pr.Count, Window: w})
	}
	return m
}

func sortGroups(g []ManifestGroup) {
	for i := 1; i < len(g); i++ {
		for j := i; j > 0 && (g[j].Authors > g[j-1].Authors || (g[j].Authors == g[j-1].Authors && g[j].NormalizedName < g[j-1].NormalizedName)); j-- {
			g[j], g[j-1] = g[j-1], g[j]
		}
	}
}

// WriteManifest menulis manifest sebagai JSON berindentasi.
func (p *Plan) WriteManifest(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(p.Manifest())
}
