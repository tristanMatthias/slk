// socketcheck connects to Socket Mode with the saved tokens and prints the
// kinds of events that arrive (never their content), for a while.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/tristanmatthias/slk/internal/slack"
)

func main() {
	c, err := slack.New()
	if err != nil {
		fmt.Println("client:", err)
		os.Exit(1)
	}
	tok := slack.AppToken()
	if tok == "" {
		fmt.Println("no app token")
		os.Exit(1)
	}
	ctx, stop := context.WithTimeout(context.Background(), 45*time.Second)
	defer stop()
	ch := make(chan slack.Event, 64)
	go c.Listen(ctx, tok, ch)
	n := 0
	for {
		select {
		case ev := <-ch:
			if ev.Type == "status" {
				fmt.Printf("%s status connected=%v err=%v\n", time.Now().Format("15:04:05"), ev.Connected, ev.Err)
				continue
			}
			n++
			fmt.Printf("%s %s %s in %s\n", time.Now().Format("15:04:05"), ev.Type, ev.Subtype, ev.Channel)
		case <-ctx.Done():
			fmt.Println("events:", n)
			return
		}
	}
}
