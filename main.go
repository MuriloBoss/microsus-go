package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Modelo de Dados
type Paciente struct {
	ID          int    `json:"id"`
	Nome        string `json:"nome"`
	Sintoma     string `json:"sintoma"`
	Prioridade  string `json:"prioridade"`
	Estado      string `json:"estado"`
	HoraChegada string `json:"horaChegada"`
	Prognostico string `json:"prognostico,omitempty"` // omitempty esconde o campo se for null
}

var (
	pacientes []Paciente
	nextID    = 1
	mu        sync.Mutex // Protege a lista contra multitread, escritas simultaneas
)

func main() {
	listener, err := net.Listen("tcp", ":8000")
	if err != nil {
		fmt.Println("Erro ao iniciar o servidor:", err)
		os.Exit(1)
	}
	defer listener.Close()

	fmt.Println("Servidor MicroSUS rodando na porta 8000...")

	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("Erro ao aceitar conexão:", err)
			continue
		}

		//Cria uma goroutine
		//goroutine é uma função executada de forma concorrente gerenciada pelo runtime da linguagem Go
		//funciona como uma "thread leve", consumindo pouca memória inicial e vai crescendo conforme necessário.
		//Desse jeito podemos ter várias goroutines simultaneamente sem sobrecarregar o sistema
		go handleConnection(conn)
	}
}

func handleConnection(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)

	//PARSER HTTP - le a request line(ex: POST /pacientes HTTP/1.1)
	requestLine, err := reader.ReadString('\n')
	if err != nil {
		return
	}

	parts := strings.Fields(requestLine)
	if len(parts) < 2 {
		return
	}
	method := parts[0]
	path := parts[1]

	fmt.Printf("[%s] %s\n", method, path)

	//PARSER HTTP - lendo os headers

	contentLength := 0
	for {
		line, err := reader.ReadString('\n')
		if err != nil || line == "\r\n" {
			break //fim dos headers(encontrou a linha vazia)
		}

		//Pegando o tam do body
		line = strings.ToLower(line)
		if strings.HasPrefix(line, "content-lenght:") {
			parts := strings.Split(line, ":")
			if len(parts) == 2 {
				//removendo espaços e convertento pra int
				contentLenght, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
			}
		}
	}

	if method == "GET" && path == "/fila" {
		handleGetFila(conn)
	} else if method == "POST" && path == "/pacientes" {
		handlePostPacientes(conn, reader, contentLenght)
	} else {
		//rota inexistente
		enviarResposta(conn, "404 Not Found", "text/plain", "Rota não encontrada")
	}
}

// HANDLERS(Controladores das rotas)
func handleGetFila(conn net.Conn) {
	html := `
			<!DOCTYPE html>
			<html>
			<head><meta charset="utf-8"><title>Fila MicroSUS</title></head>
			<body>
				<h1>Fila de Espera - MicroSUS</h1>
				<p>O HTML estático está funcionando perfeitamente no navegador!</p>
			</body>
			</html>`

	enviarResposta(conn, "200 OK", "text/html; charset=utf-8", html)
}

func handlePostPacientes(conn net.Conn, reader *bufio.Reader, contentLenght int) {
	if contentLenght == 0 {
		enviarResposta(conn, "400 Bad Request", "text/plain", "Body vazio")
		return
	}

	// le o body do socket com base no Content-lenght extraido dos headers
	body := make([]byte, contentLength)
	io.ReadFull(reader, body)

	var novoPaciente Paciente
	// convertendo o JSON recebido para a struct Paciente que foi criada
	err := json.Unmarshal(body, &novoPaciente)
	if err != nil || novoPaciente.Nome == "" || novoPaciente.Prioridade == "" {
		enviarResposta(conn, "400 Bad Request", "text/plain", "JSON inválido ou dados faltando")
		return
	}

	//protegendo a escrita na memoria utilizando Mutex
	mu.Lock()
	novoPaciente.ID = nextID
	nextID++
	novoPaciente.Estado = "EM_FILA"
	// o Go usa o formato ISO8601 de data/hora
	novoPaciente.HoraChegada = time.Now().Format("2006-01-02T15:04:05")

	pacientes = append(pacientes, novoPaciente)
	mu.Unlock() // libera pra outros cadastros acontecerem

	// converte a struct do paciente de volta para JSON
	responseJSON, _ := json.Marshal(novoPaciente)

	enviarResposta(conn, "201 Created", "application/json", string(responseJSON))
}

// Função auxiliar
func enviarResposta(conn net.Conn, status, contentType, body string) {
	resposta := fmt.Sprintf("HTTP/1.1 %s\r\n", status)
	resposta += fmt.Sprintf("Content-Type: %s\r\n", contentType)
	resposta += fmt.Sprintf("Content-Length: %d\r\n", len(body))
	resposta += "\r\n" //fim dos headers obrigatórios
	resposta += body
	conn.Write([]byte(resposta))
}
