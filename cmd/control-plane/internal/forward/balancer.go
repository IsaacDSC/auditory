package forward

import (
	"fmt"
	"net/url"
	"strings"
	"sync"
)

// Balancer escolhe o proximo no em rodizio.
type Balancer struct {
	nodes []*url.URL
	mu    sync.Mutex
	next  int
}

// ParseNodes le CONTROL_NODES. Cada item e uma URL HTTP ou HTTPS com host.
func ParseNodes(raw string) ([]*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("CONTROL_NODES is required")
	}
	parts := strings.Split(raw, ",")
	nodes := make([]*url.URL, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			return nil, fmt.Errorf("CONTROL_NODES has empty node")
		}
		parsed, err := url.Parse(item)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, fmt.Errorf("CONTROL_NODES has invalid node")
		}
		nodes = append(nodes, parsed)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("CONTROL_NODES is required")
	}
	return nodes, nil
}

// NewBalancer guarda a lista e comeca o rodizio no primeiro no.
func NewBalancer(nodes []*url.URL) *Balancer {
	return &Balancer{nodes: nodes}
}

// Next devolve o indice do proximo no e avanca o rodizio.
func (b *Balancer) Next() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	index := b.next
	b.next = (b.next + 1) % len(b.nodes)
	return index
}

// Node devolve o no desse indice.
func (b *Balancer) Node(index int) *url.URL {
	return b.nodes[index]
}

// Len e a quantidade de nos.
func (b *Balancer) Len() int {
	return len(b.nodes)
}
