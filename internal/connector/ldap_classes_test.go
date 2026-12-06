// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"maps"
	"testing"
)

func TestADFieldClasses(t *testing.T) {
	got := adFieldClasses([]adAttribute{
		{"exampleSecurityAnswer", 128, "2.5.5.12", ""},
		{"exampleKeyBlob", 0, "2.5.5.10", ""},
		{"objectGUID", 0, "2.5.5.10", ""},
		{"thumbnailPhoto", 0, "2.5.5.10", ""},
		{"exampleBadgeNumber", 0, "2.5.5.12", "Badge number"},
		{"msDS-Confidential", 128 | 1, "2.5.5.10", ""},
	})
	want := map[string]FieldClass{
		"examplesecurityanswer": {Class: "credential", Why: whyConfidential, Type: "2.5.5.12"},
		"examplekeyblob":        {Class: "credential", Why: whyBinary, Type: "2.5.5.10"},
		"msds-confidential":     {Class: "credential", Why: whyConfidential, Type: "2.5.5.10"},
		"objectguid":            {Type: "2.5.5.10"},
		"thumbnailphoto":        {Type: "2.5.5.10"},
		"examplebadgenumber":    {Type: "2.5.5.12", Description: "Badge number"},
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestAttributeTypeClasses(t *testing.T) {
	got := attributeTypeClasses([]string{
		"( 2.5.4.35 NAME 'userPassword' EQUALITY octetStringMatch SYNTAX 1.3.6.1.4.1.1466.115.121.1.40{128} )",
		"( 1.3.6.1.4.1.4203.1.3.4 NAME ( 'authPassword' 'authPwd' ) SYNTAX 1.3.6.1.4.1.4203.1.1.2 )",
		"( 2.5.4.4 NAME ( 'sn' 'surname' ) DESC 'Family name' SUP name )",
		"( 0.9.2342.19200300.100.1.60 NAME 'jpegPhoto' SYNTAX 1.3.6.1.4.1.1466.115.121.1.40 )",
		"( 2.5.4.3 NAME 'cn' DESC 'Common name' SYNTAX 1.3.6.1.4.1.1466.115.121.1.15 )",
	})
	want := map[string]FieldClass{
		"userpassword": {Class: "credential", Why: whyBinary, Type: rfcOctetString},
		"authpassword": {Class: "credential", Why: whyPassword, Type: rfcAuthPassword},
		"authpwd":      {Class: "credential", Why: whyPassword, Type: rfcAuthPassword},
		"sn":           {Description: "Family name"},
		"surname":      {Description: "Family name"},
		"jpegphoto":    {Type: rfcOctetString},
		"cn":           {Description: "Common name", Type: "1.3.6.1.4.1.1466.115.121.1.15"},
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestDeclarativeUnknownClass(t *testing.T) {
	_, err := NewDeclarative([]byte(`{"key":"x","base_url":"'https://example.org'","privacy":{"classes":{"pin":"secretish"}}}`))
	if err == nil {
		t.Fatal("a manifest with an unknown class loaded")
	}
	d, err := NewDeclarative([]byte(`{"key":"x","base_url":"'https://example.org'","privacy":{"classes":{"badge":"identifier"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.Manifest().Classes["badge"] != "identifier" {
		t.Fatalf("classes: %v", d.Manifest().Classes)
	}
}
