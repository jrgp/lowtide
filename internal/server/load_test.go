package server

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func TestSimulatedRidersMoveTogether(t *testing.T) {
	const riders, steps = 12, 8
	w := newWorld(t)
	conns := make([]*websocket.Conn, riders)
	for i := range conns {
		account := ana
		account.ID = fmt.Sprint(1000000000 + i)
		c := w.dial(w.login(account))
		conns[i] = c
		defer c.CloseNow()
		next(t, c, protocol.State)
		send(t, c, game.ActStarter, 0, 0)
		next(t, c, protocol.State)
	}

	type sample struct {
		bytes, peers int
		err          error
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	results := make(chan sample, riders)
	started := time.Now()
	for _, c := range conns {
		go func() {
			var data sample
			seen := make(map[int64]bool)
			defer func() { data.peers = len(seen); results <- data }()
			for {
				_, raw, err := c.Read(ctx)
				if err != nil {
					data.err = err
					return
				}
				var msg protocol.Message
				if err := msgpack.Unmarshal(raw, &msg); err != nil {
					data.err = err
					return
				}
				if msg.Kind != protocol.World {
					continue
				}
				data.bytes += len(raw)
				for _, step := range msg.Steps {
					seen[step.ID] = true
				}
				if msg.Move != nil && msg.Move.Seq == steps {
					if msg.Move.Rejected != 0 || msg.Pos.X != game.Start.X+steps {
						data.err = fmt.Errorf("unexpected final position or movement acknowledgment: %+v %+v", msg.Pos, msg.Move)
					}
					return
				}
			}
		}()
	}
	for seq := 1; seq <= steps; seq++ {
		raw, err := protocol.Encode(protocol.Intent{Op: game.ActMove, Arg: 2, Seq: seq})
		require.NoError(t, err)
		for _, c := range conns {
			require.NoError(t, c.Write(ctx, websocket.MessageBinary, raw))
		}
		if seq != steps {
			time.Sleep(game.StepInterval)
		}
	}
	total := 0
	for range conns {
		result := <-results
		require.NoError(t, result.err)
		require.Equal(t, riders-1, result.peers)
		total += result.bytes
	}
	t.Logf("%d authenticated sockets: %d accepted steps, %d application bytes in %s", riders, riders*steps, total, time.Since(started).Round(time.Millisecond))
}
