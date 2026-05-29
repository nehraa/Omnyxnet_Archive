package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"distcomp/distcomp/config"
	"distcomp/distcomp/node"
)

func main() {
	// Load configuration
	cfg := config.LoadFromEnv()

	// Validate configuration
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "Invalid configuration: %v\n", err)
		os.Exit(1)
	}

	// Create compute node
	computeNode, err := node.NewComputeNode(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create compute node: %v\n", err)
		os.Exit(1)
	}

	// Create context with cancellation
	ctx, cancel := context.WithCancel(context.Background())

	// Handle shutdown signals
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-sigChan
		fmt.Println("\nShutting down...")
		cancel()
	}()

	// Start the compute node
	if err := computeNode.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start compute node: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("Compute node started successfully")
	fmt.Printf("Peer ID: %s\n", computeNode.GetNodeInfo().PeerID)
	fmt.Printf("TEE Type: %s\n", cfg.TEEType)
	fmt.Printf("Max Concurrent Tasks: %d\n", computeNode.GetNodeInfo().MaxConcurrent)

	// Print initial node info
	info := computeNode.GetNodeInfo()
	fmt.Printf("Node Info:\n")
	fmt.Printf("  Uptime: %d seconds\n", info.UptimeSeconds)
	fmt.Printf("  Public Key Hash: %s\n", info.PublicKeyHash)

	// Keep running
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Println("Stopping compute node...")
			if err := computeNode.Stop(ctx); err != nil {
				fmt.Fprintf(os.Stderr, "Error stopping node: %v\n", err)
			}
			fmt.Println("Compute node stopped")
			return
		case <-ticker.C:
			// Print periodic status
			info = computeNode.GetNodeInfo()
			fmt.Printf("\rTasks - Active: %d, Pending: %d, Completed: %d, Failed: %d",
				info.ActiveTasks, info.PendingTasks, info.CompletedTasks, info.FailedTasks)
		}
	}
}
