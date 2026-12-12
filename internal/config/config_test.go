package config

import "testing"

func TestValidateAddress(t *testing.T) {
	valid := []string{
		"127.0.0.1:3000",
		"localhost:3000",
		"[2001:db8::1]:4400",
	}
	for _, addr := range valid {
		if err := ValidateTCPAddress(addr); err != nil {
			t.Fatalf("%s: %v", addr, err)
		}
	}
	if err := ValidateUDPAddress(":4400"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateListenAddress(":3000"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTCPAddress(":3000"); err == nil {
		t.Fatal("peer/target address without host should be rejected")
	}
}

func TestValidateAddressRejectsInvalidPort(t *testing.T) {
	invalid := []string{
		"127.0.0.1:0",
		"127.0.0.1:65536",
		"127.0.0.1:notaport",
		"2001:db8::1:4400",
	}
	for _, addr := range invalid {
		if err := ValidateTCPAddress(addr); err == nil {
			t.Fatalf("%s: expected error", addr)
		}
	}
}
