package main

import (
	"slices"
	"strings"
)

func queryWords(q string) []string {
	fields := strings.Fields(strings.ToLower(q))
	words := make([]string, 0, len(fields))
	for _, w := range fields {
		switch w {
		case "a", "an", "the", "to", "of", "for", "in", "on", "my", "please":
			continue
		}
		if !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return fields
	}
	return words
}

func (r *route) score(words []string) int {
	score := 0
	for _, word := range words {
		switch {
		case r.foldedID == word:
			score += 100
		case strings.HasSuffix(r.foldedID, "__"+word):
			score += 50
		case strings.Contains(r.foldedID, word):
			score += 10
		case strings.Contains(r.keywords, word):
			score++
		default:
			return -1
		}
	}
	return score
}

func (g *gateway) search(q string) results {
	words := queryWords(q)
	type candidate struct {
		route *route
		score int
	}
	var top [5]candidate
	count := 0
	// Keep only five highest scores. The input is sorted by ID to break ties.
	for _, r := range g.ordered {
		score := r.score(words)
		if score < 0 {
			continue
		}
		pos := min(count, len(top))
		count++
		for pos > 0 && top[pos-1].score < score {
			pos--
		}
		if pos < len(top) {
			copy(top[pos+1:], top[pos:])
			top[pos] = candidate{r, score}
		}
	}
	hits := results{Matches: make([]match, 0, min(count, len(top))), Truncated: count > len(top)}
	for _, c := range top[:min(count, len(top))] {
		r := c.route
		hits.Matches = append(hits.Matches, match{r.id, r.Access, r.Description, r.Schema})
	}
	return hits
}
