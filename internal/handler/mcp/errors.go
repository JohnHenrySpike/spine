package mcp

import (
	"errors"
	"maps"
	"slices"

	"github.com/rendau/spine/internal/errs"
)

var (
	errKeyMismatch = errors.New("the api key or token of this call differs from the one the MCP session was opened with")
	errKeyInvalid  = errors.New("the api key or token is not valid anymore")
)

func toolErr(err error) error {
	if full, ok := errs.AsErrFull(err); ok {
		msg := ""
		if full.Err != nil {
			msg = full.Err.Error()
		}
		if full.Desc != "" {
			if msg != "" {
				msg += ": "
			}
			msg += full.Desc
		}
		for _, field := range slices.Sorted(maps.Keys(full.Fields)) {
			msg += "; " + field + ": " + full.Fields[field]
		}
		return errors.New(msg)
	}
	if base, ok := errs.AsErr(err); ok {
		return errors.New(base.Error())
	}
	return err
}
