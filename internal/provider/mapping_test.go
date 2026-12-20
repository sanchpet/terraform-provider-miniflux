package provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	miniflux "miniflux.app/v2/client"
)

// Attributes are named after the API fields, so each one can be checked alone:
// a pair of swapped options would otherwise go unnoticed.

func TestFeedMapping(t *testing.T) {
	checkMapping(t, map[string]string{"url_rewrite_rules": "urlrewrite_rules"}, map[string]func(feedModel) any{
		"create": func(m feedModel) any { return m.creationRequest() },
		"update": func(m feedModel) any { return m.modificationRequest() },
	}, func(data []byte) (m feedModel, err error) {
		var feed miniflux.Feed
		err = json.Unmarshal(data, &feed)
		m.apply(&feed)
		return m, err
	}, "create/title", "read/category_id")
}

func TestUserSettingsMapping(t *testing.T) {
	checkMapping(t, nil, map[string]func(userSettingsModel) any{
		"update": func(m userSettingsModel) any { return m.modificationRequest() },
	}, func(data []byte) (userSettingsModel, error) {
		var user miniflux.User
		err := json.Unmarshal(data, &user)
		return *userSettingsFrom(&user, userSettingsModel{}), err
	})
}

// checkMapping sets one attribute at a time and expects the API field of the same
// name, and no other, to change in each request and back in the read.
func checkMapping[M any](t *testing.T, renamed map[string]string, requests map[string]func(M) any,
	read func([]byte) (M, error), except ...string) {
	skip := map[string]bool{}
	for _, name := range except {
		skip[name] = true
	}
	fields := reflect.TypeFor[M]()
	for i := range fields.NumField() {
		name := fields.Field(i).Tag.Get("tfsdk")
		if name == "id" {
			continue
		}
		field := name
		if renamed[name] != "" {
			field = renamed[name]
		}
		var empty, model M
		value, want := sample(t, fields.Field(i).Type)
		reflect.ValueOf(&model).Elem().Field(i).Set(reflect.ValueOf(value))

		for kind, request := range requests {
			if skip[kind+"/"+name] {
				continue
			}
			before, after := toMap(t, request(empty)), toMap(t, request(model))
			if got := fmt.Sprint(after[field]); got != fmt.Sprint(want) {
				t.Errorf("%s: %s sent as %s, want %v", kind, name, got, want)
			}
			delete(before, field)
			delete(after, field)
			if !reflect.DeepEqual(before, after) {
				t.Errorf("%s: %s also changes another field", kind, name)
			}
		}

		if skip["read/"+name] {
			continue
		}
		data, err := json.Marshal(map[string]any{field: want})
		if err != nil {
			t.Fatal(err)
		}
		got, err := read(data)
		if err != nil {
			t.Fatal(err)
		}
		if v := reflect.ValueOf(got).Field(i).Interface().(attr.Value); !v.Equal(value) {
			t.Errorf("read: %s is %s, want %s", name, v, value)
		}
	}
}

func sample(t *testing.T, kind reflect.Type) (value attr.Value, api any) {
	t.Helper()
	switch kind {
	case reflect.TypeFor[types.Bool]():
		return types.BoolValue(true), true
	case reflect.TypeFor[types.Int64]():
		return types.Int64Value(7), 7
	case reflect.TypeFor[types.Float64]():
		return types.Float64Value(1.5), 1.5
	case reflect.TypeFor[types.String]():
		return types.StringValue("sample"), "sample"
	case reflect.TypeFor[types.List]():
		return rulesToList("EntryTitle=a"), "EntryTitle=a"
	}
	t.Fatalf("no sample for %s", kind)
	return nil, nil
}

func toMap(t *testing.T, v any) (m map[string]any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(data, &m)
	}
	if err != nil {
		t.Fatal(err)
	}
	return m
}
