// Copyright (c) 2026 SetrixDB
// SPDX-License-Identifier: Apache-2.0

// Command movielens25m deriva os arquivos de faceta do benchmark MovieLens 25M
// (docs/RESULTADOS-DADOS-REAIS.md §7) a partir de movies.csv + ratings.csv.
//
// Cada avaliação vira um ID uint64 = índice da linha em ratings.csv (0-based,
// sem o cabeçalho). As facetas saem do catálogo (gênero, década do título) e da
// própria nota (>= 4,0), uma linha por ID, prontas para `setrixdb build`.
//
//	go run ./bench/movielens25m -data ml-25m -out /tmp/ml25m
//
// Escreve em streaming (um buffer por faceta): memória fica em ~5 MB mesmo com
// as 25 milhões de avaliações. O download do ml-25m.zip é do bench/movielens25m.sh.
package main

import (
	"bufio"
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ratingThreshold é o corte da faceta "nota >= 4,0" (mesmo da §7 do doc).
const ratingThreshold = 4.0

var yearRE = regexp.MustCompile(`\((\d{4})\)\s*$`)

type movie struct {
	genres []string
	decade int // 1990, 2000...; 0 = título sem ano
}

// sink grava uma faceta por arquivo (aberto na primeira escrita).
type sink struct {
	dir     string
	files   map[string]*bufio.Writer
	closers map[string]*os.File
	counts  map[string]int
}

func newSink(dir string) *sink {
	return &sink{
		dir:     dir,
		files:   map[string]*bufio.Writer{},
		closers: map[string]*os.File{},
		counts:  map[string]int{},
	}
}

func (s *sink) add(facet string, id uint64) error {
	w, ok := s.files[facet]
	if !ok {
		f, err := os.Create(filepath.Join(s.dir, facet+".txt"))
		if err != nil {
			return err
		}
		w = bufio.NewWriterSize(f, 1<<20)
		s.files[facet] = w
		s.closers[facet] = f
	}
	if _, err := fmt.Fprintln(w, id); err != nil {
		return err
	}
	s.counts[facet]++
	return nil
}

func (s *sink) close() error {
	var first error
	for name, w := range s.files {
		if err := w.Flush(); err != nil && first == nil {
			first = err
		}
		if err := s.closers[name].Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func main() {
	data := flag.String("data", "", "diretório com movies.csv e ratings.csv (ou o próprio ml-25m)")
	out := flag.String("out", "movielens25m-out", "diretório de saída das facetas")
	limit := flag.Int("limit", 0, "processar só as N primeiras avaliações (0 = todas)")
	quiet := flag.Bool("quiet", false, "não imprimir as contagens")
	flag.Parse()

	if *data == "" {
		fatal("-data é obrigatório (diretório com movies.csv e ratings.csv)")
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal("não criar %s: %v", *out, err)
	}

	movies, err := readMovies(filepath.Join(*data, "movies.csv"))
	if err != nil {
		fatal("movies.csv: %v", err)
	}

	s := newSink(*out)
	total, err := derive(filepath.Join(*data, "ratings.csv"), movies, *limit, s)
	if err != nil {
		fatal("ratings.csv: %v", err)
	}
	if err := s.close(); err != nil {
		fatal("flush: %v", err)
	}

	names := make([]string, 0, len(s.counts))
	for n := range s.counts {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !*quiet {
			fmt.Printf("%-18s %10d IDs  -> %s\n", n, s.counts[n], filepath.Join(*out, n+".txt"))
		}
	}
	if !*quiet {
		fmt.Printf("avaliações lidas: %d (%d filmes no catálogo)\n", total, len(movies))
	}
}

// readMovies lê movieId -> {gêneros, década}. Título tem vírgula dentro de
// aspas, então o CSV é lido com encoding/csv (não dá para split por vírgula).
func readMovies(path string) (map[uint64]movie, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1 // algumas linhas antigas têm título com aspas estranhas
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	if len(header) < 2 {
		return nil, fmt.Errorf("cabeçalho inesperado: %q", header)
	}

	movies := map[uint64]movie{}
	for {
		rec, err := r.Read()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			if err == csv.ErrFieldCount {
				continue
			}
			return nil, err
		}
		if len(rec) < 2 {
			continue
		}
		id, err := strconv.ParseUint(strings.TrimSpace(rec[0]), 10, 64)
		if err != nil {
			continue
		}
		m := movie{}
		if len(rec) >= 3 {
			for _, g := range strings.Split(rec[len(rec)-1], "|") {
				g = strings.TrimSpace(g)
				if g != "" && g != "(no genres listed)" {
					m.genres = append(m.genres, g)
				}
			}
		}
		if sm := yearRE.FindStringSubmatch(rec[1]); sm != nil {
			if y, err := strconv.Atoi(sm[1]); err == nil && y >= 1900 {
				m.decade = y / 10 * 10
			}
		}
		movies[id] = m
	}
	return movies, nil
}

// derive percorre ratings.csv e escreve as facetas no sink.
func derive(path string, movies map[uint64]movie, limit int, s *sink) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	r := csv.NewReader(bufio.NewReaderSize(f, 1<<20))
	r.ReuseRecord = true
	if _, err := r.Read(); err != nil { // cabeçalho
		return 0, err
	}

	n := 0
	for {
		rec, err := r.Read()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			if err == csv.ErrFieldCount {
				continue
			}
			return n, err
		}
		if len(rec) < 3 {
			continue
		}
		if limit > 0 && n >= limit {
			break
		}
		id := uint64(n) // índice da linha = ID do evento
		n++

		movieID, err := strconv.ParseUint(strings.TrimSpace(rec[1]), 10, 64)
		if err != nil {
			continue
		}
		rating, err := strconv.ParseFloat(strings.TrimSpace(rec[2]), 64)
		if err != nil {
			continue
		}
		if rating >= ratingThreshold {
			if err := s.add("rating_ge_4", id); err != nil {
				return n, err
			}
		}
		m, ok := movies[movieID]
		if !ok {
			continue
		}
		for _, g := range m.genres {
			if err := s.add("genre_"+slug(g), id); err != nil {
				return n, err
			}
		}
		if m.decade > 0 {
			if err := s.add(fmt.Sprintf("decade_%ds", m.decade), id); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

// slug mantém só ASCII (gêneros do MovieLens já são: "Sci-Fi", "Film-Noir"...).
func slug(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('_')
		}
	}
	return b.String()
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "movielens25m: "+format+"\n", args...)
	os.Exit(1)
}
