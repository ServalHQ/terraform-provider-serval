package tfruntime

import (
	"errors"
	"sync"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
)

type ClientHolder struct {
	mu     sync.RWMutex
	client papi.ClientInterface
}

func (h *ClientHolder) Set(client papi.ClientInterface) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.client = client
}

func (h *ClientHolder) Get() (papi.ClientInterface, error) {
	if h == nil {
		return nil, errors.New("provider API client is not configured")
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.client == nil {
		return nil, errors.New("provider API client is not configured")
	}
	return h.client, nil
}
