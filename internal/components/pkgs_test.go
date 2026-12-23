package components

import "testing"

func TestIsPackageFile(t *testing.T) {
	for _, n := range []string{"a.deb", "b.rpm", "c.apk"} {
		if !isPackageFile(n) {
			t.Errorf("%s not detected as a package", n)
		}
	}
	if isPackageFile("a.tar.gz") {
		t.Error("tar.gz must not be treated as a package")
	}
}

func TestAptURIsRegex(t *testing.T) {
	// `apt-get install --print-uris --reinstall -y` output.
	out := `Reading package lists... Done
The following packages will be REINSTALLED:
  apache2 apache2-bin libapache2-mod-svn
'http://deb.debian.org/debian/pool/main/a/apache2/apache2_2.4.62-1~deb12u2_amd64.deb' apache2_2.4.62-1~deb12u2_amd64.deb 195432 SHA512:abc
'file:/var/cache/apt/archives/libapache2-mod-svn_1.14.2-1_amd64.deb' libapache2-mod-svn_1.14.2-1_amd64.deb 597404 SHA512:ghi
`
	m := aptURIsRe.FindAllStringSubmatch(out, -1)
	if len(m) != 2 {
		t.Fatalf("parsed %d URIs, want 2: %v", len(m), m)
	}
	if m[0][1] != "http://deb.debian.org/debian/pool/main/a/apache2/apache2_2.4.62-1~deb12u2_amd64.deb" {
		t.Fatalf("unexpected first URI %q", m[0][1])
	}
	if m[1][1] != "file:/var/cache/apt/archives/libapache2-mod-svn_1.14.2-1_amd64.deb" {
		t.Fatalf("unexpected local URI %q", m[1][1])
	}
}

func TestIsCoreLib(t *testing.T) {
	for _, n := range []string{"libc.so.6", "libc-2.36.so", "ld-linux-x86-64.so.2", "libm.so.6", "libpthread.so.0"} {
		if !isCoreLib(n) {
			t.Errorf("%s must be provided by the host", n)
		}
	}
	for _, n := range []string{"libsvn_subr-1.so.0.0.0", "libapr-1.so.0", "libsqlite3.so.0"} {
		if isCoreLib(n) {
			t.Errorf("%s must be bundled with the component", n)
		}
	}
}

func TestIsSVNFileName(t *testing.T) {
	for _, n := range []string{exeName("svnadmin"), exeName("svnserve"), exeName("svnlook")} {
		if !isSVNFileName(n) {
			t.Errorf("%s must be recognised as a Subversion file", n)
		}
	}
	if isSVNFileName("notes.txt") {
		t.Error("unrelated file recognised as a Subversion file")
	}
}
