package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

import _ "modernc.org/sqlite"

const (
	externalAPIURL = "https://economia.awesomeapi.com.br/json/last/USD-BRL"
	serverAddr     = ":8080"

	httpFetchTimeout = 200 * time.Millisecond
	dbInsertTimeout  = 10 * time.Millisecond
)

type awesomeEnvelope struct {
	USDBRL awesomeQuote `json:"USDBRL"`
}

type awesomeQuote struct {
	Code       string `json:"code"`
	Codein     string `json:"codein"`
	Name       string `json:"name"`
	High       string `json:"high"`
	Low        string `json:"low"`
	VarBid     string `json:"varBid"`
	PctChange  string `json:"pctChange"`
	Bid        string `json:"bid"`
	Ask        string `json:"ask"`
	Timestamp  string `json:"timestamp"`
	CreateDate string `json:"create_date"`
}

type responsePayload struct {
	Bid string `json:"bid"`
}

type server struct {
	db     *sql.DB
	client *http.Client
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	dbPath := filepath.Join(".", "quotes.db")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatalf("erro ao abrir sqlite: %v", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := initSchema(db); err != nil {
		log.Fatalf("erro ao criar schema: %v", err)
	}

	s := &server{
		db: db,
		client: &http.Client{
			Timeout: httpFetchTimeout,
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/cotacao", s.handleCotacao)

	log.Printf("servidor ouvindo em %s ...", serverAddr)
	if err := http.ListenAndServe(serverAddr, logRequest(mux)); err != nil {
		log.Fatalf("erro no servidor http: %v", err)
	}
}

func initSchema(db *sql.DB) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS quotes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	code TEXT NOT NULL,
	codein TEXT NOT NULL,
	bid TEXT NOT NULL,
	name TEXT,
	created_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS idx_quotes_created_at ON quotes(created_at);
`
	_, err := db.Exec(ddl)
	return err
}

func (s *server) handleCotacao(w http.ResponseWriter, r *http.Request) {
	start := time.Now()

	ctxFetch, cancelFetch := context.WithTimeout(r.Context(), httpFetchTimeout)
	defer cancelFetch()

	q, err := s.fetchQuote(ctxFetch)
	if err != nil {
		logContextErr("fetch cotacao", err)
		httpError(w, http.StatusGatewayTimeout, "timeout ao consultar cotacao")
		return
	}

	ctxDB, cancelDB := context.WithTimeout(r.Context(), dbInsertTimeout)
	defer cancelDB()

	if err := s.saveQuote(ctxDB, q); err != nil {
		logContextErr("persistir cotacao", err)
	}

	payload := responsePayload{Bid: q.Bid}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	if err := enc.Encode(payload); err != nil {
		log.Printf("erro ao codificar resposta: %v", err)
	}

	elapsed := time.Since(start)
	log.Printf("OK /cotacao bid=%s em %s", q.Bid, elapsed)
}

func (s *server) fetchQuote(ctx context.Context) (*awesomeQuote, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, externalAPIURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		return nil, errors.New("status nao-sucesso da API externa")
	}

	var env awesomeEnvelope
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(&env); err != nil {
		return nil, err
	}
	quote := env.USDBRL
	if quote.Bid == "" {
		return nil, errors.New("campo bid vazio na resposta")
	}
	return &quote, nil
}

func (s *server) saveQuote(ctx context.Context, q *awesomeQuote) error {
	const ins = `INSERT INTO quotes (code, codein, bid, name) VALUES (?, ?, ?, ?)`
	_, err := s.db.ExecContext(ctx, ins, q.Code, q.Codein, q.Bid, q.Name)
	return err
}

func logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s from %s", r.Method, r.URL.Path, r.RemoteAddr)
		next.ServeHTTP(w, r)
	})
}

func httpError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func logContextErr(what string, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		log.Printf("ERRO CONTEXTO (%s): deadline exceeded", what)
		return
	}
	if errors.Is(err, context.Canceled) {
		log.Printf("ERRO CONTEXTO (%s): canceled", what)
		return
	}
	if os.IsTimeout(err) {
		log.Printf("ERRO CONTEXTO (%s): timeout (os-level): %v", what, err)
		return
	}
	log.Printf("ERRO (%s): %v", what, err)
}
