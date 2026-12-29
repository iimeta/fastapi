package jsonx

import "testing"

func TestSetField(t *testing.T) {

	tests := []struct{ in, want string }{
		{`{"model":"a","seed":9007199254740993,"x":{"model":"in"},"f":1.0}`, `{"model":"b","seed":9007199254740993,"x":{"model":"in"},"f":1.0}`},
		{`{ "x" : [1, null], "model" : "a" }`, `{ "x" : [1, null], "model" : "b" }`},
		{`{"model":"a","model":"c"}`, `{"model":"b","model":"b"}`},
		{`{"x":"你"}`, `{"model":"b","x":"你"}`},
		{`{}`, `{"model":"b"}`},
	}

	for _, test := range tests {
		got, err := SetField([]byte(test.in), "model", "b")
		if err != nil || string(got) != test.want {
			t.Errorf("SetField(%s) = %s, %v, want %s", test.in, got, err, test.want)
		}
	}

	for _, in := range []string{``, `[]`, `"a"`, `{"a":`} {
		if _, err := SetField([]byte(in), "model", "b"); err == nil {
			t.Errorf("SetField(%s) error = nil", in)
		}
	}
}
