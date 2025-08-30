package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

const (
	serverURL       = "http://localhost:8080/cotacao"
	clientTimeout   = 300 * time.Millisecond
	outputFileName  = "cotacao.txt"
)

type cotacaoResp struct {
	Bid string `json:"bid"`
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	ctx, cancel := context.WithTimeout(context.Background(), clientTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL, nil)
	if err != nil {
		log.Fatalf("erro ao criar request: %v", err)
	}

	httpClient := &http.Client{
		Timeout: clientTimeout,
	}

	start := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		logContextErr("request servidor", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		log.Printf("servidor respondeu status nao-sucesso: %s", resp.Status)
		os.Exit(1)
	}

	var payload cotacaoResp
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		log.Printf("erro ao decodificar JSON: %v", err)
		os.Exit(1)
	}
	if payload.Bid == "" {
		log.Printf("resposta sem campo 'bid'")
		os.Exit(1)
	}

	if err := saveToFile(payload.Bid); err != nil {
		log.Printf("erro ao salvar arquivo: %v", err)
		os.Exit(1)
	}

	elapsed := time.Since(start)
	log.Printf("cotacao recebida e salva: bid=%s (em %s)", payload.Bid, elapsed)
	fmt.Println("Dólar salvo em cotacao.txt ✔️")
}

func saveToFile(bid string) error {
	content := fmt.Sprintf("Dólar: %s\n", bid)
	return os.WriteFile(outputFileName, []byte(content), 0o644)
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
