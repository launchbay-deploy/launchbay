package secrets

// Entry is one secret as resolution sees it: the scope that holds it and its
// name. Callers hold the rest and map back by index.
type Entry struct {
	Scope Scope
	Name  string
}

// scopeOrder is the walk, narrowest first.
var scopeOrder = []Scope{ScopeApplication, ScopeApplicationGroup, ScopeOrganization}

// Resolve finds which entry a name resolves to, returning its index, or nil
// when no scope holds it.
//
// It walks application, then application group, then organization, and stops
// at the first scope holding the name: a narrower scope's secret shadows a
// wider one's. Within one scope a name is unique, so the walk is the whole
// rule; the deploy target plays no part.
func Resolve(entries []Entry, name string) *int {
	for _, scope := range scopeOrder {
		for i, entry := range entries {
			if entry.Scope == scope && entry.Name == name {
				winner := i
				return &winner
			}
		}
	}
	return nil
}

// Shadowed is the entries a name's winner hides: the other entries of that
// name, in walk order, so narrowest first. Within one scope a name is unique,
// so every one of them is at a wider scope than the winner.
func Shadowed(entries []Entry, name string) []int {
	winner := Resolve(entries, name)
	if winner == nil {
		return nil
	}
	var shadowed []int
	for _, scope := range scopeOrder {
		for i, entry := range entries {
			if i != *winner && entry.Scope == scope && entry.Name == name {
				shadowed = append(shadowed, i)
			}
		}
	}
	return shadowed
}

// ResolveAll is every visible name with the index of the entry it resolves
// to. This is what an application's effective secrets are.
func ResolveAll(entries []Entry) map[string]int {
	effective := map[string]int{}
	for _, entry := range entries {
		if _, seen := effective[entry.Name]; seen {
			continue
		}
		if winner := Resolve(entries, entry.Name); winner != nil {
			effective[entry.Name] = *winner
		}
	}
	return effective
}
