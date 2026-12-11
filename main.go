package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"alpaca/internal/chat"
	"alpaca/internal/engine"
	"alpaca/internal/model"
)

const version = "0.1.0"

func main() {
	os.Exit(run())
}

func run() int {
	var (
		modelFlag   string
		ctxFlag     int
		threadsFlag int
		tempFlag    float64
		nglFlag     int
		systemFlag  string
		showVersion bool
	)

	flag.StringVar(&modelFlag, "model", "", "Path to a .gguf model file")
	flag.IntVar(&ctxFlag, "ctx", 4096, "Context window size")
	flag.IntVar(&threadsFlag, "threads", 0, "CPU threads (0 = auto)")
	flag.Float64Var(&tempFlag, "temp", 0.7, "Sampling temperature")
	flag.IntVar(&nglFlag, "ngl", -1, "GPU layers to offload (-1 = auto)")
	flag.StringVar(&systemFlag, "system", "", "Initial system prompt")
	flag.BoolVar(&showVersion, "version", false, "Print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Alpaca %s - Portable offline terminal AI chat\n\n", version)
		fmt.Fprintf(os.Stderr, "Usage:\n")
		fmt.Fprintf(os.Stderr, "  alpaca [flags]                   Auto-detect .gguf model in folder\n")
		fmt.Fprintf(os.Stderr, "  alpaca run <name or path>        Start chat matching a model name (e.g. 'alpaca run qwen 3.8')\n")
		fmt.Fprintf(os.Stderr, "  alpaca list                      List .gguf models in this folder\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if showVersion {
		fmt.Printf("alpaca %s\n", version)
		return 0
	}

	exePath, _ := os.Executable()
	exeDir := ""
	if exePath != "" {
		exeDir = filepath.Dir(exePath)
	}
	cwd, _ := os.Getwd()

	stdin := bufio.NewReader(os.Stdin)

	args := flag.Args()
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "list", "ls":
			return listModels(exeDir, cwd)
		case "run":
			if modelFlag == "" && len(args) > 1 {
				modelFlag = strings.Join(args[1:], " ")
			}
		default:
			if modelFlag == "" {
				modelFlag = strings.Join(args, " ")
			}
		}
	}

	modelPath, err := pickModel(modelFlag, exeDir, cwd, stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nError: %v\n", err)
		pauseIfInteractive(flag.NArg() == 0 && modelFlag == "", stdin)
		return 1
	}

	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	fmt.Printf("Loading %s...\n", filepath.Base(modelPath))

	inst, err := engine.Start(ctx, engine.Config{
		ModelPath: modelPath,
		Context:   ctxFlag,
		Threads:   threadsFlag,
		GPULayers: nglFlag,
		ExeDir:    exeDir,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return 0
		}
		fmt.Fprintf(os.Stderr, "\nError: %v\n", err)
		pauseIfInteractive(flag.NArg() == 0 && modelFlag == "", stdin)
		return 1
	}
	defer inst.Stop()

	fmt.Printf("\nAlpaca %s ready (model: %s, ctx: %d)\n", version, filepath.Base(modelPath), ctxFlag)
	fmt.Println("Type your message and press Enter. Commands: /clear, /system, /help, /exit")
	fmt.Println(strings.Repeat("-", 60))

	// Enable bracketed paste so pasted multi-line text waits for Enter before sending.
	fmt.Print("\x1b[?2004h")
	defer fmt.Print("\x1b[?2004l")

	client := chat.NewClient(inst.BaseURL())
	var history []chat.Message
	systemPrompt := strings.TrimSpace(systemFlag)

	for {
		fmt.Print("\nYou > ")
		line, err := readPromptInput(stdin)
		if err != nil && len(line) == 0 {
			if errors.Is(err, io.EOF) {
				fmt.Println("\nBye!")
				return 0
			}
			return 0
		}

		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}

		if strings.HasPrefix(input, "/") {
			done, handled := handleCommand(input, &history, &systemPrompt)
			if done {
				fmt.Println("Bye!")
				return 0
			}
			if handled {
				continue
			}
		}

		messages := buildMessages(systemPrompt, history, input)

		fmt.Print("\nAlpaca > ")
		reply, err := client.Stream(ctx, messages, tempFlag, func(delta string) {
			fmt.Print(delta)
		})
		fmt.Println()

		if err != nil {
			if ctx.Err() != nil {
				fmt.Println("\nBye!")
				return 0
			}
			fmt.Fprintf(os.Stderr, "\n[Error: %v]\n", err)
			continue
		}

		history = append(history,
			chat.Message{Role: "user", Content: input},
			chat.Message{Role: "assistant", Content: reply},
		)
	}
}

func listModels(exeDir, cwd string) int {
	candidates, err := model.Discover(exeDir, cwd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if len(candidates) == 0 {
		fmt.Printf("No .gguf models found in %s\n", displayDir(cwd, exeDir))
		return 0
	}
	for _, c := range candidates {
		fmt.Printf("%-40s %10s\n", c.Name, c.HumanSize())
	}
	return 0
}

func pickModel(explicit, exeDir, cwd string, stdin *bufio.Reader) (string, error) {
	if explicit != "" {
		if info, err := os.Stat(explicit); err == nil {
			if info.IsDir() {
				return "", fmt.Errorf("%q is a directory, expected a .gguf file", explicit)
			}
			return explicit, nil
		}
	}

	candidates, err := model.Discover(cwd, exeDir)
	if err != nil {
		return "", err
	}

	if explicit != "" {
		candidates = model.Match(candidates, explicit)
		if len(candidates) == 0 {
			return "", fmt.Errorf("no .gguf model matching %q found in %s", explicit, displayDir(cwd, exeDir))
		}
	}

	switch len(candidates) {
	case 0:
		return "", fmt.Errorf(
			"no .gguf model found in %s\n\nCopy any .gguf model file into the same folder as alpaca and run it again.",
			displayDir(cwd, exeDir),
		)
	case 1:
		return candidates[0].Path, nil
	default:
		fmt.Println("Multiple models found:")
		for i, c := range candidates {
			fmt.Printf("  %d) %s (%s)\n", i+1, c.Name, c.HumanSize())
		}
		for {
			fmt.Printf("Select a model [1-%d]: ", len(candidates))
			line, err := stdin.ReadString('\n')
			if err != nil && len(line) == 0 {
				return "", errors.New("no model selected")
			}
			choice, convErr := strconv.Atoi(strings.TrimSpace(line))
			if convErr == nil && choice >= 1 && choice <= len(candidates) {
				return candidates[choice-1].Path, nil
			}
			fmt.Printf("Please enter a number between 1 and %d.\n", len(candidates))
		}
	}
}

func displayDir(exeDir, cwd string) string {
	if exeDir != "" {
		return exeDir
	}
	return cwd
}

func buildMessages(systemPrompt string, history []chat.Message, userMsg string) []chat.Message {
	msgs := make([]chat.Message, 0, len(history)+2)
	if systemPrompt != "" {
		msgs = append(msgs, chat.Message{Role: "system", Content: systemPrompt})
	}
	msgs = append(msgs, history...)
	msgs = append(msgs, chat.Message{Role: "user", Content: userMsg})
	return msgs
}

func handleCommand(input string, history *[]chat.Message, systemPrompt *string) (exit bool, handled bool) {
	fields := strings.Fields(input)
	cmd := strings.ToLower(fields[0])

	switch cmd {
	case "/exit", "/quit", "/q":
		return true, true
	case "/clear", "/reset":
		*history = nil
		fmt.Println("[Conversation cleared]")
		return false, true
	case "/system":
		arg := strings.TrimSpace(strings.TrimPrefix(input, fields[0]))
		switch {
		case arg == "":
			if *systemPrompt == "" {
				fmt.Println("[No system prompt set. Usage: /system You are a helpful assistant.]")
			} else {
				fmt.Printf("[System prompt: %s]\n", *systemPrompt)
			}
		case strings.EqualFold(arg, "clear"):
			*systemPrompt = ""
			fmt.Println("[System prompt cleared]")
		default:
			*systemPrompt = arg
			fmt.Println("[System prompt updated]")
		}
		return false, true
	case "/help", "/?":
		fmt.Println("Commands:")
		fmt.Println("  /clear            Clear conversation history")
		fmt.Println("  /system <text>    Set a system prompt ('/system clear' to remove)")
		fmt.Println("  /exit             Quit Alpaca")
		return false, true
	default:
		return false, false
	}
}

func pauseIfInteractive(noArgs bool, stdin *bufio.Reader) {
	if !noArgs {
		return
	}
	fmt.Print("\nPress Enter to exit...")
	_, _ = stdin.ReadString('\n')
}

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// readPromptInput reads user input until Enter (\n) outside of a bracketed
// paste sequence, so pasting text with newlines waits for the user to press Enter.
func readPromptInput(r *bufio.Reader) (string, error) {
	var out strings.Builder
	var escBuf strings.Builder
	inPaste := false

	for {
		b, err := r.ReadByte()
		if err != nil {
			if escBuf.Len() > 0 {
				out.WriteString(escBuf.String())
			}
			return out.String(), err
		}

		if escBuf.Len() > 0 || b == '\x1b' {
			escBuf.WriteByte(b)
			s := escBuf.String()
			switch {
			case s == pasteStart:
				inPaste = true
				escBuf.Reset()
			case s == pasteEnd:
				inPaste = false
				escBuf.Reset()
			case strings.HasPrefix(pasteStart, s) || strings.HasPrefix(pasteEnd, s):
				// Partial match; keep buffering escape sequence bytes.
			default:
				out.WriteString(s)
				escBuf.Reset()
			}
			continue
		}

		if b == '\n' && !inPaste {
			return out.String(), nil
		}
		out.WriteByte(b)
	}
}
