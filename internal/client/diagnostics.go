//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"runtime/metrics"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/protocol"
)

type diagnostics struct {
	enabled               atomic.Bool
	sent, received, moves atomic.Uint32
	acks                  uint32
	seq, rejected         int
	serverUS              int64
	id                    int
	probe, nextProbe      time.Time
	rtt                   time.Duration
	lastDraw, sampled     time.Time
	drawCount             int
	frameMax, drawTotal   time.Duration
	textures, lastTexture int
	alloc, gc             uint64
	lines                 [6]string
}

func (d *diagnostics) reconnect() {
	d.seq, d.rejected, d.serverUS = 0, 0, 0
	d.probe, d.nextProbe, d.rtt = time.Time{}, time.Time{}, 0
}

func (d *diagnostics) ack(ack protocol.MoveAck) {
	d.acks += uint32(max(0, ack.Seq-d.seq))
	d.seq, d.rejected, d.serverUS = ack.Seq, ack.Rejected, ack.ServerUS
}

func (d *diagnostics) reply(id int, now time.Time) {
	if id == d.id && !d.probe.IsZero() {
		d.rtt = now.Sub(d.probe)
		d.probe = time.Time{}
	}
}

func (d *diagnostics) frame(start time.Time) {
	if !d.enabled.Load() {
		return
	}
	if !d.lastDraw.IsZero() {
		d.frameMax = max(d.frameMax, start.Sub(d.lastDraw))
	}
	d.lastDraw = start
	d.drawCount++
	d.drawTotal += time.Since(start)
}

func (c *client) toggleDiagnostics() {
	d := &c.diag
	on := !d.enabled.Load()
	d.enabled.Store(on)
	if !on {
		return
	}
	d.sent.Store(0)
	d.received.Store(0)
	d.moves.Store(0)
	d.acks, d.drawCount, d.drawTotal, d.frameMax = 0, 0, 0, 0
	d.lastDraw, d.sampled, d.nextProbe = time.Time{}, c.now, c.now
	d.lastTexture = d.textures
	d.alloc, d.gc = heapSample()
	d.lines = [6]string{"Sampling movement…"}
}

func heapSample() (alloc, gc uint64) {
	stats := [...]metrics.Sample{
		{Name: "/gc/heap/allocs:bytes"}, {Name: "/gc/cycles/total:gc-cycles"},
	}
	metrics.Read(stats[:])
	return stats[0].Value.Uint64(), stats[1].Value.Uint64()
}

func (c *client) updateDiagnostics() {
	d := &c.diag
	if !d.enabled.Load() {
		return
	}
	now := c.now
	if c.wire != nil && c.p != nil && !now.Before(d.nextProbe) {
		select {
		case c.out <- protocol.Intent{Op: protocol.Probe, Arg: d.id + 1}:
			if !d.probe.IsZero() {
				d.rtt = 0
			}
			d.id++
			d.probe, d.nextProbe = now, now.Add(time.Second)
		default:
		}
	}
	elapsed := now.Sub(d.sampled).Seconds()
	if elapsed < 1 {
		return
	}
	rtt := "—"
	if d.rtt > 0 {
		rtt = fmt.Sprintf("%dms", d.rtt.Round(time.Millisecond).Milliseconds())
	}
	d.lines[0] = fmt.Sprintf("%.0f FPS / %.0f TPS · RTT %s", ebiten.ActualFPS(), ebiten.ActualTPS(), rtt)
	d.lines[1] = fmt.Sprintf("WS %.1f in / %.1f out per s", float64(d.received.Swap(0))/elapsed, float64(d.sent.Swap(0))/elapsed)
	d.lines[2] = fmt.Sprintf("Move %.1f / %.1f ack/s · %d pending", float64(d.moves.Swap(0))/elapsed, float64(d.acks)/elapsed, c.move.n)
	d.lines[3] = fmt.Sprintf("%d rejected · %d reconciled · %.1fms srv", d.rejected, c.move.corrections, float64(d.serverUS)/1000)
	d.lines[4] = fmt.Sprintf("Frame max %.1fms · draw %.1fms", float64(d.frameMax)/float64(time.Millisecond),
		float64(d.drawTotal)/float64(time.Millisecond)/float64(max(1, d.drawCount)))
	alloc, gc := heapSample()
	d.lines[5] = fmt.Sprintf("%.0f KiB/s · %d GC · %d textures", float64(alloc-d.alloc)/1024/elapsed, gc-d.gc, d.textures-d.lastTexture)
	d.alloc, d.gc, d.lastTexture = alloc, gc, d.textures
	d.sampled, d.acks, d.drawCount, d.drawTotal, d.frameMax = now, 0, 0, 0, 0
}

func (d *diagnostics) draw(dst *ebiten.Image, scene image.Rectangle) {
	if !d.enabled.Load() {
		return
	}
	r := image.Rect(scene.Min.X+4, scene.Min.Y+26, scene.Max.X-4, scene.Min.Y+34+len(d.lines)*smallFont.line())
	panel(dst, r)
	for i, line := range d.lines {
		smallFont.draw(dst, r.Min.X+4, r.Min.Y+4+i*smallFont.line(), smallFont.fit(line, r.Dx()-8), paper)
	}
}
