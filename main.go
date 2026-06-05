package main

import (
	"fmt"
	"net"
	"os"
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
