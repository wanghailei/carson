package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

const noOwnerHeading = "No owner record (made outside carson, so whose they are cannot be told; a person must settle them):"

// status shows main against GitHub, the main working tree, every task grouped by the session that owns it, the tasks carson does not
// own last, and the branches of tasks declared abandoned. It changes nothing.
func status(m Machine, args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(m.Out, "carson status takes no arguments; it shows every task.")
		return refused
	}
	repo, err := openRepository(m.Dir)
	if errors.Is(err, errNotARepository) {
		fmt.Fprintln(m.Out, m.notOpened().Error())
		return failed
	}
	if err != nil {
		fmt.Fprintf(m.Out, unreadableRepository+"\n", reason(err))
		return failed
	}
	fmt.Fprintln(m.Out, repo.mainAgainstGitHub())
	fmt.Fprintln(m.Out, repo.mainTree())
	m.showTasks(repo)
	repo.showAbandoned(m)
	return done
}

func (m Machine) showTasks(repo *repository) {
	tasks := repo.tasks()
	if len(tasks) == 0 {
		fmt.Fprintln(m.Out, "No tasks under way.")
		return
	}
	type group struct {
		heading string
		lines   []string
	}
	var order []string
	var unowned []string
	groups := map[string]*group{}
	for _, t := range tasks {
		line := fmt.Sprintf("%s at %s: %s", t.name(), t.path, repo.state(t))
		key, heading := "", ""
		if t.admin == "" {
			heading = "Owner unknown (git keeps no administrative folder that points to it):"
			key = "special:" + heading
		} else if record, found, err := readOwner(t.admin); err != nil {
			heading = "Owner record unreadable (" + err.Error() + "):"
			key = "special:" + heading
		} else if !found {
			unowned = append(unowned, line)
			continue
		} else {
			heading = m.ownerHeading(record)
			key = m.ownerGroupKey(record, heading)
		}
		if _, seen := groups[key]; !seen {
			order = append(order, key)
			groups[key] = &group{heading: heading}
		}
		groups[key].lines = append(groups[key].lines, line)
	}
	if len(unowned) > 0 {
		order = append(order, "unowned")
		groups["unowned"] = &group{heading: noOwnerHeading, lines: unowned}
	}
	fmt.Fprintln(m.Out, "Tasks:")
	for _, key := range order {
		g := groups[key]
		fmt.Fprintln(m.Out, "  "+g.heading)
		for _, line := range g.lines {
			fmt.Fprintln(m.Out, "    "+line)
		}
	}
}

// showAbandoned lists the branches of tasks declared abandoned, and how to take one up again.
func (r *repository) showAbandoned(m Machine) {
	out, err := git(r.top, "for-each-ref", "--format=%(refname:short)", "refs/heads/abandoned/")
	if err != nil {
		fmt.Fprintf(m.Out, "Abandoned tasks: cannot be listed (%s).\n", reason(err))
		return
	}
	branches := lines(out)
	if len(branches) == 0 {
		return
	}
	checkedOut := map[string]bool{}
	for _, w := range r.worktrees {
		checkedOut[w.branch] = true
	}
	shown := false
	for _, branch := range branches {
		if checkedOut[branch] {
			continue // it is listed with the tasks
		}
		if !shown {
			fmt.Fprintln(m.Out, "Abandoned tasks (take one up again with: carson adopt <task>):")
			shown = true
		}
		held := "what it holds against main is unknown"
		if ahead, err := r.notOnMain(branch); err == nil {
			held = plural(ahead, "commit") + " not on main"
		}
		fmt.Fprintf(m.Out, "  %s: branch %s at %s, %s.\n", strings.TrimPrefix(branch, "abandoned/"), branch, r.short(branch), held)
	}
}

// ownerHeading names a session and whether it is live: "Claude session 4e7a91d2-a065, live:".
func (m Machine) ownerHeading(record Record) string {
	state, why := m.livenessOf(record)
	said := state.String()
	if state == unknown {
		said += " (" + why + ")"
	}
	return capitalised(ownerName(record)) + ", " + said + ":"
}

// ownerGroupKey distinguishes owners by full session identity (or terminal process and start time) rather than by the abbreviated
// display heading, so two distinct sessions sharing a short prefix never merge into one group.
func (m Machine) ownerGroupKey(record Record, heading string) string {
	if record.Harness == "terminal" {
		return "terminal:" + strconv.Itoa(record.PID) + ":" + record.Started + ":" + heading
	}
	return record.Harness + ":" + record.Session + ":" + heading
}

func (t task) name() string {
	if t.branch != "" {
		return t.branch
	}
	return filepath.Base(t.path)
}

func capitalised(word string) string {
	if word == "" {
		return word
	}
	runes := []rune(word)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
