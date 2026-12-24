package player

import (
	"bufio"
	"encoding/json"
	"net"
)

type Event struct {
	Event           string          `json:"event"`
	Reason          string          `json:"reason,omitempty"`
	Name            string          `json:"name,omitempty"`
	Data            json.RawMessage `json:"data,omitempty"`
	PlaylistEntryID int             `json:"playlist_entry_id,omitempty"`
}

func Events(conn net.Conn) <-chan Event {
	ch := make(chan Event)
	go func() {
		defer close(ch)
		r := bufio.NewReader(conn)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			var ev Event
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				continue
			}
			if ev.Event == "" {
				continue
			}
			ch <- ev
		}
	}()
	return ch
}
