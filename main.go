package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Modelo de Dados
// As "tags" `json:"..."` definem como cada campo é serializado/desserializado.
// Ex: o campo Nome em Go vira "nome" no JSON enviado/recebido pela API.
type Paciente struct {
	ID          int    `json:"id"`
	Nome        string `json:"nome"`
	Sintoma     string `json:"sintoma"`
	Prioridade  string `json:"prioridade"` // "vermelho", "amarelo", "verde" (triagem tipo Manchester)
	Estado      string `json:"estado"`     // "EM_FILA", "EM_ATENDIMENTO", "ATENDIDO" (máquina de estados)
	HoraChegada string `json:"horaChegada"`
	Prognostico string `json:"prognostico,omitempty"` // omitempty esconde o campo se for null
}

// Estado global da aplicação (banco de dados em memória).
// Como várias goroutines acessam estas variáveis ao mesmo tempo, o Mutex é
// obrigatório para evitar "race conditions" (corrupção por escrita simultânea).
var (
	pacientes []Paciente // "tabela" de pacientes
	nextID    = 1        // gerador de IDs auto-incremento
	mu        sync.Mutex // Protege a lista contra multithread, escritas simultaneas
)

func main() {
	// Abre um socket TCP na porta 8000.
	// web (como Gin/Echo) — protocolo HTTP
	listener, err := net.Listen("tcp", ":8000")
	if err != nil {
		fmt.Println("Erro ao iniciar o servidor:", err)
		os.Exit(1)
	}
	defer listener.Close()

	fmt.Println("Servidor MicroSUS rodando na porta 8000...")

	// Loop infinito: o servidor fica eternamente aceitando novas conexões.
	for {
		// Accept() bloqueia até um cliente conectar e devolve a conexão.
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
		if strings.HasPrefix(line, "content-length:") {
			parts := strings.Split(line, ":")
			if len(parts) == 2 {
				//removendo espaços e convertento pra int
				contentLength, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
			}
		}
	}
	// ROTEADOR: como não há framework, comparamos método + caminho manualmente
	// para decidir qual handler (controlador) deve responder a requisição.
	if method == "POST" && path == "/pacientes" {
		handlePostPacientes(conn, reader, contentLength)
	} else if method == "GET" && path == "/fila" {
		handleGetFila(conn)
	} else if method == "POST" && path == "/chamar" {
		handleChamar(conn)
	} else if method == "GET" && path == "/estatisticas" {
		handleEstatisticas(conn)
	} else if method == "GET" && strings.HasPrefix(path, "/pacientes/") {
		//rota: GET /pacientes/{id}
		handleGetPaciente(conn, path)
	} else if method == "POST" && strings.HasPrefix(path, "/pacientes/") && strings.HasSuffix(path, "finalizar") {
		//rota: POST /pacientes/{id}/finalizar
		handleFinalizar(conn, reader, contentLength, path)
	} else {
		//rota inexistente
		enviarResposta(conn, "404 Not Found", "text/plain", "Rota não encontrada")
	}
}

// HANDLERS(Controladores das rotas)
func handleGetFila(conn net.Conn) {
	mu.Lock()
	defer mu.Unlock()

	//filtra apenas queme está EM_FILA
	var fila []Paciente
	for _, p := range pacientes {
		if p.Estado == "EM_FILA" {
			fila = append(fila, p)
		}
	}

	//ordenando a fila por prioridade (coração da triagem)
	//Damos um "peso" numérico a cada cor: vermelho=1 (urgente) vem antes de verde=3.
	//SliceStable mantém a ordem de chegada entre pacientes de mesma prioridade (FIFO).
	sort.SliceStable(fila, func(i, j int) bool {
		peso := map[string]int{"vermelho": 1, "amarelo": 2, "verde": 3}
		return peso[fila[i].Prioridade] < peso[fila[j].Prioridade]
	})

	html := `<!DOCTYPE html><html><head><meta charset="utf-8"><title>Fila MicroSUS</title>
	<style>body{font-family:sans-serif;} table{width:100%;border-collapse:collapse;} th,td{padding:8px;border:1px solid #ccc;text-align:left;}</style>
	</head><body><h1>Fila de Espera</h1><table><tr><th>ID</th><th>Nome</th><th>Sintoma</th><th>Prioridade</th><th>Hora</th></tr>`

	for _, p := range fila {
		html += fmt.Sprintf("<tr><td>%d</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>",
			p.ID, p.Nome, p.Sintoma, p.Prioridade, p.HoraChegada)
	}
	html += `</table></body></html>`

	enviarResposta(conn, "200 OK", "text/html; charset=utf-8", html)
}

func handleChamar(conn net.Conn) {
	mu.Lock()
	defer mu.Unlock()

	var indexParaChamar = -1 // -1 = "ainda não achei ninguém"
	melhorPeso := 99         // começa alto para qualquer prioridade ser "melhor"

	//Busca pelo paciente EM_FILA com maior prioridade(menor peso).
	//Percorre todos uma vez guardando o índice do mais urgente encontrado até agora.
	pesoMap := map[string]int{"vermelho": 1, "amarelo": 2, "verde": 3}
	for i, p := range pacientes {
		if p.Estado == "EM_FILA" {
			pesoAtual := pesoMap[p.Prioridade]
			if pesoAtual < melhorPeso {
				melhorPeso = pesoAtual
				indexParaChamar = i
			}
		}
	}

	//Se ninguém estava EM_FILA, o índice continua -1 -> fila vazia.
	if indexParaChamar == -1 {
		enviarResposta(conn, "404 Not Found", "application/json", `{"erro": "Fila vazia"}`)
		return
	}

	//transição de estado: EM_FILA -> EM_ATENDIMENTO
	pacientes[indexParaChamar].Estado = "EM_ATENDIMENTO"
	responseJSON, _ := json.Marshal(pacientes[indexParaChamar])
	enviarResposta(conn, "200 OK", "application/json", string(responseJSON))

}

func handleFinalizar(conn net.Conn, reader *bufio.Reader, contentLength int, path string) {
	// Extrai o ID da URL (ex: /pacientes/1/finalizar -> 1)
	partesPath := strings.Split(path, "/")
	idStr := partesPath[2]
	id, err := strconv.Atoi(idStr)
	if err != nil {
		enviarResposta(conn, "400 Bad Request", "text/plain", "ID inválido")
		return
	}

	// Lê o corpo da requisição para pegar o prognóstico
	body := make([]byte, contentLength)
	io.ReadFull(reader, body)
	var dados struct {
		Prognostico string `json:"prognostico"`
	}
	json.Unmarshal(body, &dados)

	mu.Lock()
	defer mu.Unlock()

	for i, p := range pacientes {
		if p.ID == id {
			// Validações da Máquina de Estados (Transições Inválidas).
			// Só é possível finalizar quem está EM_ATENDIMENTO. Qualquer outro
			// estado é uma transição proibida e responde 409 Conflict.

			// Não pode "pular" o atendimento: precisa ser chamado antes.
			if p.Estado == "EM_FILA" {
				enviarResposta(conn, "409 Conflict", "application/json", `{"erro": "Paciente está EM_FILA. Chame-o primeiro."}`)
				return
			}
			// ATENDIDO é estado terminal: não dá pra finalizar duas vezes.
			if p.Estado == "ATENDIDO" {
				enviarResposta(conn, "409 Conflict", "application/json", `{"erro": "Paciente já está ATENDIDO. Estado terminal."}`)
				return
			}

			// Sucesso: Transição EM_ATENDIMENTO -> ATENDIDO
			pacientes[i].Estado = "ATENDIDO"
			pacientes[i].Prognostico = dados.Prognostico
			responseJSON, _ := json.Marshal(pacientes[i])
			enviarResposta(conn, "200 OK", "application/json", string(responseJSON))
			return
		}
	}

	enviarResposta(conn, "404 Not Found", "application/json", `{"erro": "Paciente não encontrado"}`)
}

func handleGetPaciente(conn net.Conn, path string) {
	idStr := strings.TrimPrefix(path, "/pacientes/")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		enviarResposta(conn, "400 Bad Request", "text/plain", "ID inválido")
		return
	}

	mu.Lock()
	defer mu.Unlock()
	for _, p := range pacientes {
		if p.ID == id {
			responseJSON, _ := json.Marshal(p)
			enviarResposta(conn, "200 OK", "application/json", string(responseJSON))
			return
		}
	}
	enviarResposta(conn, "404 Not Found", "application/json", `{"erro": "Paciente não encontrado"}`)
}

func handleEstatisticas(conn net.Conn) {
	mu.Lock()
	defer mu.Unlock()

	stats := map[string]interface{}{
		"total_pacientes": len(pacientes),
		"por_estado":      map[string]int{"EM_FILA": 0, "EM_ATENDIMENTO": 0, "ATENDIDO": 0},
		"por_prioridade":  map[string]int{"vermelho": 0, "amarelo": 0, "verde": 0},
	}

	for _, p := range pacientes {
		// Incrementa os contadores de forma dinâmica
		estados := stats["por_estado"].(map[string]int)
		estados[p.Estado]++

		prioridades := stats["por_prioridade"].(map[string]int)
		prioridades[p.Prioridade]++
	}

	responseJSON, _ := json.Marshal(stats)
	enviarResposta(conn, "200 OK", "application/json", string(responseJSON))
}

func handlePostPacientes(conn net.Conn, reader *bufio.Reader, contentLength int) {
	if contentLength == 0 {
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
// Monta uma resposta HTTP "na mão", seguindo o formato do protocolo:
//  1. Linha de status (ex: HTTP/1.1 200 OK)
//  2. Headers (Content-Type, Content-Length)
//  3. Uma linha em branco separando os headers do conteúdo
//  4. O corpo (body) da resposta
//
// O \r\n (CRLF) é o separador de linha exigido pelo HTTP.
func enviarResposta(conn net.Conn, status, contentType, body string) {
	resposta := fmt.Sprintf("HTTP/1.1 %s\r\n", status)
	resposta += fmt.Sprintf("Content-Type: %s\r\n", contentType)
	resposta += fmt.Sprintf("Content-Length: %d\r\n", len(body)) // tamanho do body em bytes
	resposta += "\r\n"                                           //fim dos headers obrigatórios
	resposta += body
	conn.Write([]byte(resposta)) // escreve os bytes diretamente no socket TCP
}
