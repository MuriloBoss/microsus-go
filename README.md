# MicroSUS 🏥

Servidor HTTP de **triagem hospitalar** escrito do zero em Go, sem frameworks web.
Toda a camada HTTP (parser da request, leitura de headers, montagem da resposta) é
implementada manualmente sobre sockets TCP puros (`net.Listen`), com foco em
**concorrência** via *goroutines* e segurança de acesso à memória via *mutex*.

> 📚 Projeto desenvolvido para fins **acadêmicos**, com o objetivo de estudar na
> prática o protocolo HTTP, programação de redes, concorrência e máquinas de estado.

---

## ✨ Conceitos demonstrados

- **HTTP "na unha"** — parsing da *request line* (`POST /pacientes HTTP/1.1`), leitura
  dos headers, extração do `Content-Length` e montagem manual da resposta HTTP.
- **Sockets TCP** — uso direto de `net.Listen` / `listener.Accept`, sem `net/http`.
- **Concorrência** — cada conexão é tratada em uma *goroutine* dedicada (`go handleConnection`).
- **Segurança em memória** — a lista de pacientes é compartilhada e protegida por
  `sync.Mutex` contra escritas simultâneas (condições de corrida).
- **Máquina de estados** — cada paciente percorre os estados `EM_FILA → EM_ATENDIMENTO → ATENDIDO`,
  com validação de transições inválidas.
- **Triagem por prioridade** — fila ordenada pelo protocolo de cores (vermelho > amarelo > verde).

---

## 🗂️ Modelo de dados

```go
type Paciente struct {
    ID          int    // gerado automaticamente
    Nome        string
    Sintoma     string
    Prioridade  string // "vermelho", "amarelo", "verde"
    Estado      string // "EM_FILA", "EM_ATENDIMENTO", "ATENDIDO"
    HoraChegada string // ISO 8601
    Prognostico string // preenchido ao finalizar o atendimento
}
```

### Máquina de estados

```
   cadastro            /chamar              /finalizar
  ───────────►  EM_FILA ───────► EM_ATENDIMENTO ───────► ATENDIDO
                                                          (terminal)
```

- Finalizar um paciente que ainda está `EM_FILA` → **409 Conflict** (chame-o primeiro).
- Finalizar um paciente já `ATENDIDO` → **409 Conflict** (estado terminal).

> ⚠️ Os dados ficam **apenas em memória** — ao reiniciar o servidor, a fila é zerada.

---

## 🚀 Como executar

Pré-requisito: **Go 1.26+** instalado.

```bash
# Clonar o repositório
git clone <url-do-repositorio>
cd microsus-go

# Rodar o servidor
go run main.go
```

O servidor sobe em:

```
Servidor MicroSUS rodando na porta 8000...
```

Para compilar um binário:

```bash
go build -o microsus main.go
./microsus
```

---

## 📡 Endpoints

| Método | Rota                          | Descrição                                              |
| ------ | ----------------------------- | ------------------------------------------------------ |
| `POST` | `/pacientes`                  | Cadastra um novo paciente (entra em `EM_FILA`)         |
| `GET`  | `/fila`                       | Página **HTML** com a fila ordenada por prioridade     |
| `POST` | `/chamar`                     | Chama o paciente de maior prioridade (→ atendimento)   |
| `GET`  | `/pacientes/{id}`             | Consulta um paciente por ID (JSON)                     |
| `POST` | `/pacientes/{id}/finalizar`   | Finaliza o atendimento e registra o prognóstico        |
| `GET`  | `/estatisticas`               | Contadores por estado e por prioridade (JSON)          |

---

## 🧪 Exemplos de uso (cURL)

### Cadastrar um paciente

```bash
curl -X POST http://localhost:8000/pacientes \
  -H "Content-Type: application/json" \
  -d '{"nome": "Maria Silva", "sintoma": "Dor no peito", "prioridade": "vermelho"}'
```

Resposta (`201 Created`):

```json
{
  "id": 1,
  "nome": "Maria Silva",
  "sintoma": "Dor no peito",
  "prioridade": "vermelho",
  "estado": "EM_FILA",
  "horaChegada": "2026-06-24T10:30:00"
}
```

### Ver a fila (no navegador)

Abra [http://localhost:8000/fila](http://localhost:8000/fila) — retorna uma tabela HTML
ordenada por prioridade.

### Chamar o próximo paciente

```bash
curl -X POST http://localhost:8000/chamar
```

### Consultar um paciente

```bash
curl http://localhost:8000/pacientes/1
```

### Finalizar o atendimento

```bash
curl -X POST http://localhost:8000/pacientes/1/finalizar \
  -H "Content-Type: application/json" \
  -d '{"prognostico": "Paciente estável, encaminhado para observação"}'
```

### Estatísticas

```bash
curl http://localhost:8000/estatisticas
```

Resposta:

```json
{
  "total_pacientes": 1,
  "por_estado": { "EM_FILA": 0, "EM_ATENDIMENTO": 0, "ATENDIDO": 1 },
  "por_prioridade": { "vermelho": 1, "amarelo": 0, "verde": 0 }
}
```

---

## 🧱 Estrutura do projeto

```
microsus-go/
├── go.mod        # definição do módulo (Go 1.26)
├── main.go       # servidor completo: parser HTTP, handlers e lógica de triagem
└── README.md
```

| Função                  | Responsabilidade                                              |
| ----------------------- | ------------------------------------------------------------ |
| `main`                  | Sobe o listener TCP e aceita conexões em loop                |
| `handleConnection`      | Faz o parsing HTTP e roteia para o handler correto           |
| `handlePostPacientes`   | Cadastra paciente, gera ID e timestamp                       |
| `handleGetFila`         | Monta a página HTML da fila ordenada                          |
| `handleChamar`          | Seleciona o paciente de maior prioridade                     |
| `handleGetPaciente`     | Busca paciente por ID                                        |
| `handleFinalizar`       | Valida transições de estado e registra o prognóstico         |
| `handleEstatisticas`    | Agrega contadores por estado e prioridade                    |
| `enviarResposta`        | Função auxiliar que monta a resposta HTTP bruta              |

---

## 🎯 Prioridades de triagem

| Cor        | Peso | Significado                          |
| ---------- | ---- | ------------------------------------ |
| 🔴 vermelho | 1    | Emergência — atendimento imediato    |
| 🟡 amarelo  | 2    | Urgência — atendimento prioritário   |
| 🟢 verde    | 3    | Pouca urgência — atendimento normal  |

Quanto **menor o peso**, maior a prioridade — tanto na ordenação da fila quanto na
escolha do próximo paciente a ser chamado.

---

## 📝 Licença

Projeto acadêmico de uso livre para fins de estudo.
