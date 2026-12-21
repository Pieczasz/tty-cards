package game

import "fmt"

type Module struct {
	Name       string
	Slug       string
	MinPlayers int
	MaxPlayers int
	Factory    func() Rules
}

type Registry struct {
	modules map[string]Module
	order   []string
}

func NewRegistry(mods ...Module) *Registry {
	r := &Registry{
		modules: make(map[string]Module, len(mods)),
		order:   make([]string, 0, len(mods)),
	}
	names := make(map[string]bool, len(mods))
	for _, m := range mods {
		if defect := r.wiringDefect(m, names[m.Name]); defect != "" {
			panic("game.NewRegistry: " + defect)
		}
		names[m.Name] = true
		r.modules[m.Slug] = m
		r.order = append(r.order, m.Slug)
	}
	return r
}

func (r *Registry) wiringDefect(m Module, nameTaken bool) string {
	_, slugTaken := r.modules[m.Slug]
	switch {
	case m.Name == "" || m.Slug == "" || m.Factory == nil:
		return fmt.Sprintf("%q (slug %q): Name, Slug, and Factory are required", m.Name, m.Slug)
	case m.MinPlayers < 1 || m.MaxPlayers < m.MinPlayers:
		return fmt.Sprintf("%q: seat bounds %d..%d", m.Name, m.MinPlayers, m.MaxPlayers)
	case nameTaken:
		return fmt.Sprintf("%q declared twice", m.Name)
	case slugTaken:
		return fmt.Sprintf("slug %q declared twice", m.Slug)
	}
	return ""
}

func (r *Registry) Modules() []Module {
	mods := make([]Module, len(r.order))
	for i, slug := range r.order {
		mods[i] = r.modules[slug]
	}
	return mods
}

func (r *Registry) Module(slug string) (Module, bool) {
	m, ok := r.modules[slug]
	return m, ok
}
