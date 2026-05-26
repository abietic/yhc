package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/abietic/yhc/engine"
)

func main() {
	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		CWD:                mustCwd(),
		CustomSystemPrompt: "You are a helpful AI assistant.",
		MaxTurns:           50,
	})

	fmt.Println("eino-agent> Type a prompt or /exit")

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "/exit" || input == "/quit" {
			fmt.Println("Goodbye.")
			break
		}
		if input == "" {
			continue
		}

		events, _ := eng.SubmitMessage(nil, input)
		for evt := range events {
			switch evt.Type {
			case engine.EventAssistant:
				if evt.AssistantMessage != nil {
					fmt.Print(evt.AssistantMessage.Content)
				}
			default:
				// Skip other events for now
			}
		}
		fmt.Println()
	}
}

func mustCwd() string {
	d, err := os.Getwd()
	if err != nil {
		return "/tmp"
	}
	return d
}
