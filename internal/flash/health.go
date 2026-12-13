package flash

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	cardHealthOffset = 16 << 20
	cardHealthSample = 8 << 20
)

// CheckCardHealth samples reported capacity and speed without installing an image.
// The caller must exclusively open a known card after the owner accepts the risk
// to any existing data on a defective or counterfeit device.
func CheckCardHealth(ctx context.Context, raw Device, size int64, notify func(Progress)) (*CardSpeed, error) {
	if size < probeMinSize || size%512 != 0 {
		return nil, errors.New("invalid capacity for the card health check")
	}
	if notify == nil {
		notify = func(Progress) {}
	}
	sample := Range{Offset: cardHealthOffset, Length: cardHealthSample}
	p := &Plan{Mode: "install", Size: size, Probes: capacityProbes(size), Writes: []Write{{Range: sample}}}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	disk := &guardedDevice{Device: deviceErrors{raw}, plan: p}
	if err := checkCapacity(ctx, disk, p, notify); err != nil {
		return nil, err
	}
	notify(Progress{Phase: "preflight", Name: SpeedCheck})
	speed, err := measureLatency(ctx, disk, p)
	if err != nil {
		return nil, err
	}
	if err = healthWrite(ctx, disk, sample, speed); err != nil {
		return nil, err
	}
	speed.judge()
	return speed, nil
}

func healthWrite(ctx context.Context, disk Device, sample Range, speed *CardSpeed) (err error) {
	old := make([]byte, sample.Length)
	if n, e := disk.ReadAt(old, sample.Offset); e != nil {
		return e
	} else if int64(n) != sample.Length {
		return io.ErrUnexpectedEOF
	}
	test := make([]byte, sample.Length)
	if _, err = rand.Read(test); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	defer func() {
		restore := copyRange(context.Background(), disk, bytes.NewReader(old), sample.Offset, 0, sample.Length, nil)
		if restore == nil {
			restore = disk.Sync()
		}
		if restore == nil {
			forgetCached(disk, sample.Offset, sample.Length)
			restore = verify(context.Background(), disk, bytes.NewReader(old), sample.Offset, 0, sample.Length, nil)
		}
		if restore != nil {
			err = errors.Join(err, fmt.Errorf("restoring card health sample: %w", restore))
		}
	}()
	started := time.Now()
	if err = copyRange(ctx, disk, bytes.NewReader(test), sample.Offset, 0, sample.Length, nil); err != nil {
		return err
	}
	if err = disk.Sync(); err != nil {
		return err
	}
	speed.WriteMBps = float64(sample.Length) / (1 << 20) / time.Since(started).Seconds()
	forgetCached(disk, sample.Offset, sample.Length)
	return verify(ctx, disk, bytes.NewReader(test), sample.Offset, 0, sample.Length, nil)
}
