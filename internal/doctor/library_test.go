package doctor

import (
	"reflect"
	"runtime"
	"testing"
)

func TestSplitCompilerFlags(t *testing.T) {
	for _, tt := range []struct {
		name    string
		input   string
		want    []string
		wantErr bool
		posix   bool // Backslashes are path separators on Windows.
	}{
		{name: "empty"},
		{name: "escaped path", input: `-I/a\ b/include -L/a\ b/lib -lcurl`, want: []string{"-I/a b/include", "-L/a b/lib", "-lcurl"}, posix: true},
		{name: "quoted path", input: `cc -I"/a b/include" '-DVALUE=a b'`, want: []string{"cc", "-I/a b/include", "-DVALUE=a b"}},
		{name: "double quote escapes", input: `"a\qb\"c\\d"`, want: []string{`a\qb"c\d`}, posix: true},
		{name: "single quote literal", input: `'-DVALUE=\$x'`, want: []string{`-DVALUE=\$x`}},
		{name: "empty argument", input: `cc "" -g`, want: []string{"cc", "", "-g"}},
		{name: "line continuation", input: "\\\n -g", want: []string{"-g"}, posix: true},
		{name: "no shell expansion", input: `"$(some-command)" "$VALUE"`, want: []string{"$(some-command)", "$VALUE"}},
		{name: "unterminated quote", input: `-I"/a b`, wantErr: true},
		{name: "unterminated escape", input: "-g\\", wantErr: true, posix: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.posix && runtime.GOOS == "windows" {
				t.Skip("POSIX escaping")
			}
			got, err := splitCompilerFlags(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr = %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("flags = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWindowsToolPathsKeepBackslashes(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows path separators")
	}
	got, err := splitCompilerFlags(`C:\Windows\System32\cmd.exe /c "C:\Program Files\edit.exe" 'D:\a b'`)
	want := []string{`C:\Windows\System32\cmd.exe`, "/c", `C:\Program Files\edit.exe`, `D:\a b`}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q: %v", got, want, err)
	}
}
