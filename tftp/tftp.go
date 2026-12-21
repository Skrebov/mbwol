// Package tftp serves fixed markers, never executable GRUB configuration.
package tftp

import (
	"errors"
	"io"
	"strings"

	"github.com/bducha/mbwol/grub"
	"github.com/pin/tftp/v3"
)

func New(store *grub.Store) *tftp.Server {
	return tftp.NewServer(func(path string, rf io.ReaderFrom) error {
		transfer := rf.(tftp.OutgoingTransfer)
		// GRUB versions differ in whether the RRQ includes a leading slash.
		choice, valid := strings.CutPrefix(strings.TrimPrefix(path, "/"), "boot/")
		if !valid {
			return errors.New("file not found")
		}
		complete, ok := store.Marker(transfer.RemoteAddr().IP.String(), choice)
		if !ok {
			return errors.New("file not found")
		}
		const marker = "1\n"
		transfer.SetSize(int64(len(marker)))
		if _, err := rf.ReadFrom(strings.NewReader(marker)); err != nil {
			return err
		}
		complete()
		return nil
	}, nil)
}
