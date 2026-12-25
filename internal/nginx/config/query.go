package config

// ParseArgs parses a single directive line without a trailing semicolon or
// block. It is useful when constructing a small directive to edit.
func ParseArgs(source string) ([]Token, error) {
	return Lex(source)
}

// Arg returns the logical value of argument i, or "" when it does not exist.
func (d *Directive) Arg(i int) string {
	if d == nil || i < 0 || i >= len(d.Args) {
		return ""
	}
	return d.Args[i].Value
}

// ArgToken returns argument token i.
func (d *Directive) ArgToken(i int) (Token, bool) {
	if d == nil || i < 0 || i >= len(d.Args) {
		return Token{}, false
	}
	return d.Args[i], true
}

// ArgsValues returns all argument values.
func (d *Directive) ArgsValues() []string {
	if d == nil {
		return nil
	}
	out := make([]string, len(d.Args))
	for i, arg := range d.Args {
		out[i] = arg.Value
	}
	return out
}

// ChildrenNamed returns direct children with the given name.
func (d *Directive) ChildrenNamed(name string) []*Directive {
	if d == nil {
		return nil
	}
	var out []*Directive
	for _, child := range d.Children {
		if child.Name == name {
			out = append(out, child)
		}
	}
	return out
}

// FirstChild returns the first direct child with the given name.
func (d *Directive) FirstChild(name string) *Directive {
	if d == nil {
		return nil
	}
	for _, child := range d.Children {
		if child.Name == name {
			return child
		}
	}
	return nil
}

// Walk visits d and all descendants in source order. Returning false from fn
// skips the children of the current directive.
func (d *Directive) Walk(fn func(*Directive) bool) {
	if d == nil {
		return
	}
	if !fn(d) {
		return
	}
	for _, child := range d.Children {
		child.Walk(fn)
	}
}

// Walk visits all top-level directives and their descendants.
func (c *Config) Walk(fn func(*Directive) bool) {
	if c == nil {
		return
	}
	for _, d := range c.Directives {
		d.Walk(fn)
	}
}

// DirectivesNamed returns all matching directives anywhere in the tree.
func (c *Config) DirectivesNamed(name string) []*Directive {
	var out []*Directive
	c.Walk(func(d *Directive) bool {
		if d.Name == name {
			out = append(out, d)
		}
		return true
	})
	return out
}

// FindDirectives returns all directives with the given name.
func (c *Config) FindDirectives(name string) []*Directive {
	return c.DirectivesNamed(name)
}

// FindDirective returns the first directive with the given name.
func (c *Config) FindDirective(name string) *Directive {
	if c == nil {
		return nil
	}
	var found *Directive
	c.Walk(func(d *Directive) bool {
		if found != nil {
			return false
		}
		if d.Name == name {
			found = d
			return false
		}
		return true
	})
	return found
}

// TopLevel returns top-level directives with the given name.
func (c *Config) TopLevel(name string) []*Directive {
	if c == nil {
		return nil
	}
	var out []*Directive
	for _, d := range c.Directives {
		if d.Name == name {
			out = append(out, d)
		}
	}
	return out
}

// Servers returns all server blocks.
func (c *Config) Servers() []*Directive {
	return c.TopLevel("server")
}

// FindServer returns the server block whose server_name matches name. When
// name is empty, the first server block is returned. If no exact match is
// found, nil is returned.
func (c *Config) FindServer(name string) *Directive {
	servers := c.Servers()
	if name == "" {
		if len(servers) > 0 {
			return servers[0]
		}
		return nil
	}
	for _, server := range servers {
		for _, sn := range server.ChildrenNamed("server_name") {
			for _, arg := range sn.Args {
				if arg.Value == name {
					return server
				}
			}
		}
	}
	return nil
}

// FindLocation finds a direct location block on server by path expression.
func (s *Directive) FindLocation(path string) *Directive {
	if s == nil {
		return nil
	}
	for _, loc := range s.ChildrenNamed("location") {
		if locationPath(loc) == path {
			return loc
		}
	}
	return nil
}

// FindLocations returns all direct location blocks.
func (s *Directive) FindLocations() []*Directive {
	if s == nil {
		return nil
	}
	return s.ChildrenNamed("location")
}

func locationPath(loc *Directive) string {
	if loc == nil || len(loc.Args) == 0 {
		return ""
	}
	if len(loc.Args) == 1 {
		return loc.Args[0].Value
	}
	// Modifiers like '=', '^~', '~' and '~*' are separated by a space from
	// the path. Joining them makes matching unambiguous for callers.
	return loc.Args[0].Value + " " + loc.Args[1].Value
}

// FindLocation finds a location block in server. The path may be either the
// bare path ("/api/") or include a modifier ("^~ /api/").
func FindLocation(server *Directive, path string) *Directive {
	if server == nil {
		return nil
	}
	for _, loc := range server.ChildrenNamed("location") {
		if locationPath(loc) == path {
			return loc
		}
		if len(loc.Args) > 0 && loc.Args[len(loc.Args)-1].Value == path {
			return loc
		}
	}
	return nil
}

// FindDirective finds the first directive with the given name.
func FindDirective(c *Config, name string) *Directive {
	return c.FindDirective(name)
}

// FindServer finds a server block by server_name.
func FindServer(c *Config, name string) *Directive {
	return c.FindServer(name)
}

// ReplaceArgument is a method form of the package-level ReplaceArgument.
func (d *Directive) ReplaceArgument(source string, index int, value string) (Edit, error) {
	return ReplaceArgument(source, d, index, value)
}

// ApplyEdits applies edits to the configuration source.
func (c *Config) ApplyEdits(edits []Edit) (string, error) {
	return ApplyEdits(c.Source, edits)
}

// Diff compares the configuration source with a modified version.
func (c *Config) Diff(after string) string {
	return Diff(c.Source, after)
}
