package main

import (
	"log"
	"net/http"
	"os"

	"github.com/IsaacDSC/auditory/cmd/control-plane/internal/auth"
	"github.com/IsaacDSC/auditory/cmd/control-plane/internal/forward"
	"github.com/IsaacDSC/auditory/cmd/control-plane/internal/handle"
)

func main() {
	catalog, err := auth.ParseProjects(os.Getenv("CONTROL_PROJECTS"))
	if err != nil {
		log.Fatal(err)
	}
	nodes, err := forward.ParseNodes(os.Getenv("CONTROL_NODES"))
	if err != nil {
		log.Fatal(err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	proxy := handle.New(catalog, forward.NewBalancer(nodes))
	log.Printf("Starting control plane on :%s", port)
	if err := http.ListenAndServe(":"+port, proxy.Handler()); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
