package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	vegeta "github.com/tsenart/vegeta/v12/lib"
)

var (
	leaderMu    sync.Mutex
	leaderKnown bool
	leaderOK    bool
	leaderAt    time.Time
)

type sample struct {
	cpu float64
	mem float64
}

type totals struct {
	cpu  float64
	mem  float64
	disk float64
}

func main() {
	user := os.Getenv("LOAD_USER")
	pass := os.Getenv("LOAD_PASS")
	if user == "" || pass == "" {
		fmt.Fprintln(os.Stderr, "LOAD_USER and LOAD_PASS are required")
		os.Exit(1)
	}
	base := envOr("LOAD_URL", "http://localhost:8080")
	if err := waitLeader(base); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	samples := map[string][]sample{}
	var sampleMu sync.Mutex
	stopSample := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopSample:
				return
			case <-ticker.C:
				sampleMu.Lock()
				collect(samples)
				sampleMu.Unlock()
			}
		}
	}()

	rates := []int{10, 25, 50, 100, 200}
	best := 0
	var last vegeta.Metrics
	switched := false
	for _, rate := range rates {
		if !node1IsLeader() {
			switched = true
			break
		}
		metrics := attack(base, user, pass, rate, &switched)
		last = metrics
		if switched {
			break
		}
		if metrics.Requests > 0 && metrics.Success == 1 {
			best = rate
			continue
		}
		break
	}
	close(stopSample)

	sampleMu.Lock()
	resources, sum := summarize(samples)
	sampleMu.Unlock()

	limitLine := fmt.Sprintf("limite medido: %d req/s", best)
	switchLine := "A lideranca permaneceu no no 1 durante a medicao."
	if switched {
		switchLine = "A lideranca saiu do no 1. A medicao parou e o relatorio registra a troca."
	}

	report := fmt.Sprintf(`# Carga e custo local

## Limite medido

%s
%s

A maior taxa em que todas as escritas da etapa foram commitadas: %d req/s.

Ultima etapa: requests %d, success %.2f, latencia media %s.

## Recurso observado

CPU media, memoria maxima e disco de cada no, do MinIO e do Control Plane.

| Servico | CPU | memoria | disco |
| --- | --- | --- | --- |
%s
total: CPU %.2f%%, memoria %.2f MiB, disco %.2f MiB. O total e a soma dos 5 nos, do MinIO e do Control Plane.

Custo operacional local: a conta usa o CPU, a memoria e o disco observados. Nao ha preco de nuvem.
`, limitLine, switchLine, best, last.Requests, last.Success, last.Latencies.Mean, resources, sum.cpu, sum.mem, sum.disk)

	if err := os.MkdirAll("docs/perf", 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile("docs/perf/001-carga-e-custo.md", []byte(report), 0o644); err != nil {
		panic(err)
	}
	fmt.Print(report)
}

func attack(base, user, pass string, rate int, switched *bool) vegeta.Metrics {
	body, _ := json.Marshal(map[string]any{
		"metadata": map[string]any{
			"key":        "load",
			"event_name": "load.audit",
		},
		"data": map[string]any{"n": 1},
	})
	targeter := vegeta.NewStaticTargeter(vegeta.Target{
		Method: http.MethodPost,
		URL:    base + "/audit",
		Body:   body,
		Header: http.Header{
			"Content-Type":     []string{"application/json"},
			"X-Request-ID":     []string{"load-req"},
			"X-Correlation-ID": []string{"load-corr"},
			"Authorization":    []string{basicAuth(user, pass)},
		},
	})
	attacker := vegeta.NewAttacker()
	var metrics vegeta.Metrics
	for res := range attacker.Attack(targeter, vegeta.Rate{Freq: rate, Per: time.Second}, 3*time.Second, "audit") {
		metrics.Add(res)
		if !node1IsLeader() {
			*switched = true
			break
		}
	}
	metrics.Close()
	if *switched {
		return metrics
	}

	bulk, _ := json.Marshal(map[string]any{
		"events": []map[string]any{{
			"metadata": map[string]any{"key": "load", "event_name": "load.bulk"},
			"data":     map[string]any{"n": 1},
		}},
	})
	bulkTarget := vegeta.NewStaticTargeter(vegeta.Target{
		Method: http.MethodPost,
		URL:    base + "/audit/bulk",
		Body:   bulk,
		Header: http.Header{
			"Content-Type":     []string{"application/json"},
			"X-Request-ID":     []string{"load-bulk"},
			"X-Correlation-ID": []string{"load-corr"},
			"Authorization":    []string{basicAuth(user, pass)},
		},
	})
	for res := range attacker.Attack(bulkTarget, vegeta.Rate{Freq: rate, Per: time.Second}, 3*time.Second, "bulk") {
		metrics.Add(res)
		if !node1IsLeader() {
			*switched = true
			break
		}
	}
	metrics.Close()
	return metrics
}

func waitLeader(base string) error {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(base + "/ping")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && node1IsLeader() {
				return nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("node1 is not leader")
}

func node1IsLeader() bool {
	leaderMu.Lock()
	defer leaderMu.Unlock()
	if leaderKnown && time.Since(leaderAt) < 250*time.Millisecond {
		return leaderOK
	}
	out, err := exec.Command("docker", "compose", "logs", "node1", "--no-log-prefix").CombinedOutput()
	if err != nil {
		leaderKnown = true
		leaderOK = false
		leaderAt = time.Now()
		return false
	}
	leader := false
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "node node1 is leader") {
			leader = true
		}
		if strings.Contains(line, "node node1 sees leader") {
			leader = false
		}
	}
	leaderKnown = true
	leaderOK = leader
	leaderAt = time.Now()
	return leader
}

func collect(samples map[string][]sample) {
	out, err := exec.Command("docker", "stats", "--no-stream", "--format", "{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}").CombinedOutput()
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			continue
		}
		name := serviceName(fields[0])
		if name == "" {
			continue
		}
		cpu, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(fields[1]), "%"), 64)
		mem := parseMiB(strings.TrimSpace(strings.Split(fields[2], "/")[0]))
		samples[name] = append(samples[name], sample{cpu: cpu, mem: mem})
	}
}

func summarize(samples map[string][]sample) (string, totals) {
	order := []string{"node1", "node2", "node3", "node4", "node5", "MinIO", "control-plane"}
	var b strings.Builder
	var sum totals
	for _, name := range order {
		points := samples[name]
		var cpuSum, memMax float64
		for _, point := range points {
			cpuSum += point.cpu
			if point.mem > memMax {
				memMax = point.mem
			}
		}
		cpu := 0.0
		if len(points) > 0 {
			cpu = cpuSum / float64(len(points))
		}
		disk := diskMiB(name)
		b.WriteString(fmt.Sprintf("| %s | %.2f%% | %.2f MiB | %.2f MiB |\n", name, cpu, memMax, disk))
		sum.cpu += cpu
		sum.mem += memMax
		sum.disk += disk
	}
	return b.String(), sum
}

func diskMiB(name string) float64 {
	if name == "control-plane" {
		return 0
	}
	container := "auditory-" + name + "-1"
	path := "/data"
	if name == "MinIO" {
		container = "auditory-minio"
	}
	out, err := exec.Command("docker", "exec", container, "du", "-sk", path).CombinedOutput()
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return 0
	}
	kb, _ := strconv.ParseFloat(fields[0], 64)
	return kb / 1024
}

func serviceName(container string) string {
	switch {
	case strings.Contains(container, "node1"):
		return "node1"
	case strings.Contains(container, "node2"):
		return "node2"
	case strings.Contains(container, "node3"):
		return "node3"
	case strings.Contains(container, "node4"):
		return "node4"
	case strings.Contains(container, "node5"):
		return "node5"
	case strings.Contains(container, "minio") && !strings.Contains(container, "init"):
		return "MinIO"
	case strings.Contains(container, "control-plane"):
		return "control-plane"
	default:
		return ""
	}
}

func basicAuth(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func parseMiB(raw string) float64 {
	raw = strings.TrimSpace(raw)
	switch {
	case strings.HasSuffix(raw, "GiB"):
		v, _ := strconv.ParseFloat(strings.TrimSuffix(raw, "GiB"), 64)
		return v * 1024
	case strings.HasSuffix(raw, "MiB"):
		v, _ := strconv.ParseFloat(strings.TrimSuffix(raw, "MiB"), 64)
		return v
	case strings.HasSuffix(raw, "KiB"):
		v, _ := strconv.ParseFloat(strings.TrimSuffix(raw, "KiB"), 64)
		return v / 1024
	default:
		return 0
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
