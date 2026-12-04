//go:build rumo_demo

package main

import (
	"context"
	"io"
)

func sendDemoJourneyMessage(ctx context.Context, to, title, body, id string, pdf []byte) error {
	return deliverLocalMessage(ctx, "jornada@rumo.test", to, title, id+"@rumo.test", func(w io.Writer) error { return journeyMessageBody(w, body, pdf) })
}
