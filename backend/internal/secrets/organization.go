package secrets

import (
	"fmt"
	"sort"

	"launchbay/internal/secretref"
)

// OrganizationInstance is a backend an organization declared for itself, as
// stored. It is a name and a type and nothing else: every one is decentralized,
// so there are no connection details for Launchbay to hold.
type OrganizationInstance struct {
	Name string
	Type string
}

// OrganizationRegistry is the backends one organization can use: the
// installation's, filtered to that organization, plus its own.
//
// It is built per lookup rather than cached. Nothing here is opened, so there
// is no client to reuse and nothing that can go stale; the cost is a map build
// over a handful of entries.
type OrganizationRegistry struct {
	registry  *Registry
	instances []*Instance
	byName    map[string]*Instance
	byPrefix  map[string]string
	byDefault *Instance
	unusable  []UnusableInstance
}

// UnusableInstance is a row an organization stored that the registry cannot
// offer, and the sentence explaining why.
type UnusableInstance struct {
	Name   string
	Type   string
	Reason string
}

// ForOrganization merges an organization's own backends onto the configured
// ones.
//
// It cannot fail. A row it cannot use is set aside rather than taking the view
// down with it: a declaration is checked when it is made, so a row that has
// since become unusable — because the operator configured an installation
// backend of the same name, say — is a row this organization must still be
// able to see and delete. Failing the whole view would take out the very
// listing that offers the delete, along with every secret operation the
// organization has. Secrets pointing at a set-aside row stop resolving, which
// is how a reference to a deleted backend already behaves.
func (r *Registry) ForOrganization(orgName string, own []OrganizationInstance) *OrganizationRegistry {
	view := &OrganizationRegistry{
		registry:  r,
		byName:    map[string]*Instance{},
		byPrefix:  map[string]string{},
		byDefault: r.byName[TypeDatabase],
	}

	// Installation backends first, so an organization's own name is checked
	// against them rather than the other way round.
	for _, instance := range r.AvailableTo(orgName) {
		view.add(instance)
	}

	for _, declared := range own {
		instance, err := view.accept(declared)
		if err != nil {
			view.unusable = append(view.unusable,
				UnusableInstance{Name: declared.Name, Type: declared.Type, Reason: err.Error()})
			continue
		}
		view.add(instance)
	}

	return view
}

func (v *OrganizationRegistry) add(instance *Instance) {
	v.instances = append(v.instances, instance)
	v.byName[instance.Name] = instance
	v.byPrefix[secretref.BackendEnvPrefix(instance.Name)] = instance.Name
}

// Accepts reports whether one more backend could be declared here. It is the
// gate a declaration passes through, and the same check that later decides
// whether a stored row is still usable.
func (v *OrganizationRegistry) Accepts(declared OrganizationInstance) error {
	_, err := v.accept(declared)
	return err
}

func (v *OrganizationRegistry) accept(declared OrganizationInstance) (*Instance, error) {
	instance, err := v.registry.organizationInstance(declared)
	if err != nil {
		return nil, err
	}

	if taken, exists := v.byName[declared.Name]; exists {
		if taken.OwnedByOrganization {
			return nil, fmt.Errorf("this organization already has a secret backend called %q", taken.Name)
		}
		return nil, fmt.Errorf(
			"this installation already offers a secret backend called %q, so the name cannot be used again", taken.Name)
	}

	// The prefix is the real constraint: a satellite reads a backend from
	// settings named after it, so two names that reduce to one prefix would
	// have it read both from the same store.
	prefix := secretref.BackendEnvPrefix(declared.Name)
	if other, collides := v.byPrefix[prefix]; collides {
		return nil, fmt.Errorf(
			"secret backends %q and %q both become %s when uppercased with hyphens as underscores, "+
				"so a satellite would read both from the same settings and one would resolve from the other's store",
			other, declared.Name, prefix)
	}

	return instance, nil
}

// organizationInstance turns a stored row into an instance, refusing anything
// an organization may not declare.
func (r *Registry) organizationInstance(declared OrganizationInstance) (*Instance, error) {
	if err := secretref.ValidateBackendName(declared.Name); err != nil {
		return nil, err
	}

	definition, known := r.types[declared.Type]
	if !known {
		return nil, fmt.Errorf("secret backend %q has unknown type %q", declared.Name, declared.Type)
	}
	if definition.AlwaysCentralized {
		return nil, fmt.Errorf(
			"backend type %q is one only Launchbay itself can reach, so an organization cannot declare one; it is offered by the operator or not at all",
			declared.Type)
	}

	// Always decentralized, whatever the type would allow. A centralized
	// instance would mean Launchbay holding this organization's credentials,
	// which is a separate decision and a separate ticket.
	return &Instance{
		Name:                declared.Name,
		Type:                declared.Type,
		Centralized:         false,
		Capabilities:        definition.Capabilities,
		OwnedByOrganization: true,
		validateKey:         definition.ValidateKey,
		organizations:       map[string]bool{},
	}, nil
}

// Unusable lists the rows set aside, so the organization can be shown what it
// stored and why it is not on offer.
func (v *OrganizationRegistry) Unusable() []UnusableInstance { return v.unusable }

// Available lists what this organization may use, built-in first.
func (v *OrganizationRegistry) Available() []*Instance { return v.instances }

// Default is the backend a secret uses when it names none.
func (v *OrganizationRegistry) Default() *Instance { return v.byDefault }

// Lookup finds a backend by name. A name this organization cannot use is
// reported as unknown rather than forbidden: its existence is not that
// organization's business.
func (v *OrganizationRegistry) Lookup(name string) (*Instance, error) {
	instance, ok := v.byName[name]
	if !ok {
		return nil, fmt.Errorf("unknown secret backend %q", name)
	}
	return instance, nil
}

// DeclarableTypes are the backend types an organization may declare for
// itself, in alphabetical order so a form renders them the same way twice.
//
// A type that only exists inside the control plane is not among them, for the
// reason organizationInstance gives when it refuses one.
func (r *Registry) DeclarableTypes() []string {
	var names []string
	for name, definition := range r.types {
		if definition.AlwaysCentralized {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
