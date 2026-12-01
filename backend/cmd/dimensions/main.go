package main

import (
	"fmt"
	"launchbay/internal/logic"
	"os"
	"strings"

	"github.com/charmbracelet/glamour"
)

func main() {
	// Load configuration
	jsonData, err := os.ReadFile("deployment-config.json")
	if err != nil {
		fmt.Printf("Error reading config: %v\n", err)
		return
	}

	validator, err := logic.LoadFromJSON(jsonData)
	if err != nil {
		fmt.Printf("Error loading config: %v\n", err)
		return
	}

	// Get all valid combinations
	combinations := validator.GetAllValidCombinations()

	if len(combinations) == 0 {
		fmt.Println("No valid combinations found")
		return
	}

	// Get dimension names for table headers
	dimensions := validator.GetAllDimensions()

	// Build markdown table
	var md strings.Builder
	md.WriteString("# All Valid Combinations\n\n")

	// Table header
	md.WriteString("|")
	for _, dim := range dimensions {
		md.WriteString(" " + dim + " |")
	}
	md.WriteString("\n")

	// Table separator
	md.WriteString("|")
	for range dimensions {
		md.WriteString(" --- |")
	}
	md.WriteString("\n")

	// Table rows
	for _, combo := range combinations {
		md.WriteString("|")
		for _, dim := range dimensions {
			md.WriteString(" " + combo[dim] + " |")
		}
		md.WriteString("\n")
	}

	md.WriteString(fmt.Sprintf("\n**Total: %d valid combinations**\n", len(combinations)))

	// Render with glamour
	r, err := glamour.NewTermRenderer(
		glamour.WithAutoStyle(),
		glamour.WithWordWrap(0),
	)
	if err != nil {
		fmt.Printf("Error creating renderer: %v\n", err)
		return
	}

	out, err := r.Render(md.String())
	if err != nil {
		fmt.Printf("Error rendering: %v\n", err)
		return
	}

	fmt.Print(out)
}
