package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func valid() Machine {
	return Machine{Name: " nas ", MAC: "AA-BB-CC-DD-EE-FF", Broadcast: "192.168.1.255"}
}

func TestNormalize(t *testing.T) {
	m := valid()
	if err := m.Normalize(); err != nil {
		t.Fatal(err)
	}
	if want := (Machine{Name: "nas", MAC: "aa:bb:cc:dd:ee:ff", Broadcast: "192.168.1.255", Port: 9}); m != want {
		t.Errorf("got %+v, want %+v", m, want)
	}

	for _, host := range []string{"192.168.1.10", "fe80::1", "nas", "nas.home.lan"} {
		m := valid()
		m.Host, m.CheckPort = host, 22
		if err := m.Normalize(); err != nil {
			t.Errorf("host %q: %v", host, err)
		}
	}

	bad := map[string]func(*Machine){
		"empty name":      func(m *Machine) { m.Name = "  " },
		"bad mac":         func(m *Machine) { m.MAC = "xx" },
		"empty broadcast": func(m *Machine) { m.Broadcast = "" },
		"ipv6 broadcast":  func(m *Machine) { m.Broadcast = "ff02::1" },
		"port range":      func(m *Machine) { m.Port = 65536 },
		"negative port":   func(m *Machine) { m.Port = -1 },
		"host only":       func(m *Machine) { m.Host = "nas" },
		"check port only": func(m *Machine) { m.CheckPort = 22 },
		"host with port":  func(m *Machine) { m.Host, m.CheckPort = "nas:22", 22 },
	}
	for name, change := range bad {
		m := valid()
		change(&m)
		if m.Normalize() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestStore(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "with space?.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	m := Machine{Name: "nas", MAC: "aa:bb:cc:dd:ee:ff", Broadcast: "10.0.0.255", Port: 9}
	if err := s.Create(ctx, &m); err != nil {
		t.Fatal(err)
	}
	dup := m
	if err := s.Create(ctx, &dup); !errors.Is(err, ErrDuplicateMAC) {
		t.Errorf("duplicate create: %v", err)
	}
	m.Name, m.Host, m.CheckPort = "renamed", "nas", 22
	if err := s.Update(ctx, m); err != nil {
		t.Fatal(err)
	}
	s.Close()

	// Data must survive a restart, and migrations must not run twice.
	if s, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.Get(ctx, m.ID); err != nil || got != m {
		t.Errorf("Get = %+v, %v; want %+v", got, err, m)
	}
	if err := s.Delete(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, m.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after delete: %v", err)
	}
	if err := s.Update(ctx, m); !errors.Is(err, ErrNotFound) {
		t.Errorf("Update after delete: %v", err)
	}
	if err := s.Delete(ctx, m.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Delete: %v", err)
	}
}
