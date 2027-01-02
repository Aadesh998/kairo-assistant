package agent

import (
	"encoding/json"
	"slices"
	"strings"

	"kairo/internal/policy"
)

const allowedKey = "allowed.programs"

// Allowed lists the programs the owner allowed for good.
func (a *Agent) Allowed() []string {
	list := []string{}
	json.Unmarshal([]byte(a.Store.Get(allowedKey)), &list)
	return list
}

func (a *Agent) setAllowed(list []string) {
	slices.Sort(list)
	data, _ := json.Marshal(slices.Compact(list))
	a.Store.Set(allowedKey, string(data))
}

// Disallow makes Kairo ask for a program again, in every chat.
func (a *Agent) Disallow(program string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.setAllowed(slices.DeleteFunc(a.Allowed(), func(p string) bool { return p == program }))
	for session, list := range a.granted {
		a.granted[session] = slices.DeleteFunc(list, func(p string) bool { return p == program })
	}
}

func (a *Agent) allow(session string, programs []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.granted == nil {
		a.granted = map[string][]string{}
	}
	list := a.Allowed()
	for _, p := range programs {
		if policy.Lasting(p) {
			list = append(list, p)
		}
		a.granted[session] = append(a.granted[session], p)
	}
	a.setAllowed(list)
}

// notAllowed are the programs the owner has not allowed for this chat yet.
func (a *Agent) notAllowed(session string, programs []string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	known := append(a.Allowed(), a.granted[session]...)
	return slices.DeleteFunc(slices.Clone(programs), func(p string) bool { return slices.Contains(known, p) })
}

// offer is the text of the button that allows these programs from now on.
func offer(programs []string) string {
	names := strings.Join(programs, ", ")
	if slices.ContainsFunc(programs, func(p string) bool { return !policy.Lasting(p) }) {
		return "Allow " + names + " in this chat"
	}
	return "Always allow " + names
}
