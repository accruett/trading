// Package catalog lists the strategies a user can pick.
package catalog

import (
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/collection/macross"
)

// NewRegistry returns a registry holding every strategy.
func NewRegistry() (*strategy.Registry, error) {
	r := strategy.NewRegistry()
	if err := r.Register("macross", macross.Definition); err != nil {
		return nil, err
	}
	return r, nil
}
