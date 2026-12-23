package config

import (
	"context"
	"debug/elf"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// NormalizeSVNBinDir accepts a directory, or a path to one of the subversion executables,
// and returns the directory that is expected to contain svnadmin/svnserve/svnlook/svn.
func NormalizeSVNBinDir(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return filepath.Dir(p)
	}
	return filepath.Clean(p)
}

// HasSVNBin reports whether dir holds the svnadmin executable.
func HasSVNBin(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	return isFile(filepath.Join(dir, exeFile("svnadmin")))
}

// FallbackSVNBinDir returns dir when it holds svnadmin; otherwise the directory found on
// PATH; otherwise "". It keeps a stale configured path (for example a directory an
// interrupted online install created but never filled) from hiding a working installation.
// An empty configuration is returned unchanged: it already means "use PATH".
func FallbackSVNBinDir(dir string) string {
	dir = NormalizeSVNBinDir(dir)
	if dir == "" || HasSVNBin(dir) {
		return dir
	}
	if p, err := exec.LookPath(exeFile("svnadmin")); err == nil {
		return filepath.Dir(p)
	}
	return dir
}

func exeFile(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func isBinDir(name string) bool {
	return strings.EqualFold(name, "bin") || strings.EqualFold(name, "sbin")
}

// ApacheModuleNames returns the module base names required by the generated Apache configuration.
func ApacheModuleNames() []string {
	if runtime.GOOS == "windows" {
		return []string{"authn_core", "authn_file", "authz_core", "authz_user", "auth_basic",
			"authn_socache", "alias", "mime", "log_config", "setenvif", "socache_shmcb", "ssl", "rewrite",
			"dav", "dav_svn", "authz_svn"}
	}
	return []string{"mpm_event", "authn_core", "authn_file", "authz_core", "authz_user", "auth_basic",
		"authn_socache", "alias", "mime", "log_config", "unixd", "setenvif", "socache_shmcb", "ssl", "rewrite",
		"dav", "dav_svn", "authz_svn"}
}

// ModulesFromDir returns the required modules that physically exist under dir.
func ModulesFromDir(dir string, names []string) []ApacheModule {
	out := make([]ApacheModule, 0, len(names))
	for _, n := range names {
		f := filepath.Join(dir, "mod_"+n+".so")
		if isFile(f) {
			out = append(out, ApacheModule{Name: n + "_module", File: f})
		}
	}
	return out
}

// ApacheRootFor derives the installation root from an Apache executable path.
func ApacheRootFor(binary string) string {
	if strings.TrimSpace(binary) == "" || !strings.ContainsAny(binary, `/\`) {
		return ""
	}
	if !isFile(binary) {
		return ""
	}
	d := filepath.Dir(binary)
	if isBinDir(filepath.Base(d)) || strings.EqualFold(filepath.Base(d), "libexec") {
		return filepath.Dir(d)
	}
	return d
}

// findApacheBinary locates the httpd/apache2 executable inside an Apache installation root.
func findApacheBinary(root string) string {
	if root == "" {
		return ""
	}
	for _, c := range []string{
		filepath.Join(root, "bin", exeFile("httpd")),
		filepath.Join(root, "bin", exeFile("apache2")),
		filepath.Join(root, "sbin", exeFile("apache2")),
		filepath.Join(root, exeFile("httpd")),
		filepath.Join(root, exeFile("apache2")),
	} {
		if isFile(c) {
			return c
		}
	}
	return ""
}

// ApacheModuleDirs returns candidate module directories for an Apache installation root.
func ApacheModuleDirs(root string) []string {
	dirs := []string{}
	if root != "" {
		dirs = append(dirs,
			filepath.Join(root, "modules"),
			filepath.Join(root, "lib", "apache2", "modules"),
			filepath.Join(root, "libexec"),
		)
	}
	dirs = append(dirs, "/usr/lib/apache2/modules", "/usr/lib64/httpd/modules", "/usr/lib/httpd/modules", "/usr/libexec/apache2")
	return dirs
}

// DiscoverApacheModules locates the required modules under root or standard system directories.
func DiscoverApacheModules(root string) []ApacheModule {
	names := ApacheModuleNames()
	for _, dir := range ApacheModuleDirs(root) {
		if !dirExists(dir) {
			continue
		}
		if mods := ModulesFromDir(dir, names); len(mods) >= 4 {
			return mods
		}
	}
	return nil
}

// ResolveApache fills Binary/ServerRoot/Modules from the configured paths without inventing
// files that do not exist. External mode is returned unchanged.
func ResolveApache(ac ApacheConfig) ApacheConfig {
	if ac.Mode == "external" {
		return ac
	}
	root := strings.TrimSpace(ac.ServerRoot)
	binary := strings.TrimSpace(ac.Binary)

	// A binary path inside a <root>/bin or <root>/sbin directory identifies the root.
	if root == "" && binary != "" && (filepath.IsAbs(binary) || strings.ContainsAny(binary, `/\`)) && isFile(binary) {
		d := filepath.Dir(binary)
		if isBinDir(filepath.Base(d)) {
			root = filepath.Dir(d)
		} else {
			root = d
		}
	}
	// If ServerRoot itself points at a bin/sbin directory, step up to the installation root.
	if root != "" && isBinDir(filepath.Base(root)) {
		if parent := filepath.Dir(root); dirExists(parent) {
			root = parent
		}
	}
	// Locate the httpd executable when it is not configured, no longer exists, or is
	// still the default command name ("httpd"/"apache2") while root holds its own copy.
	bare := binary != "" && !strings.ContainsAny(binary, `/\`)
	if binary == "" || (!bare && !isFile(binary)) || bare {
		if b := findApacheBinary(root); b != "" && (binary == "" || bare || !isFile(binary)) {
			binary = b
		}
	}
	ac.ServerRoot = root
	if binary != "" {
		ac.Binary = binary
	}
	// Keep the operator's module list when it already covers the required modules;
	// otherwise fill it from what is present on disk.
	if len(ac.Modules) == 0 || len(ApacheMissingModules(ac.Modules, apacheProbeBinaries(root, binary)...)) > 0 {
		if mods := DiscoverApacheModules(root); len(mods) > 0 {
			ac.Modules = mods
		}
	}
	return ac
}

// apacheProbeBinaries returns paths whose ELF symbols can reveal statically built-in
// Apache modules: the configured binary and the libexec copy a standalone install keeps
// behind its bin/ launcher script.
func apacheProbeBinaries(root, binary string) []string {
	out := []string{}
	if binary != "" {
		out = append(out, binary)
	}
	if root != "" && binary != "" {
		out = append(out, filepath.Join(root, "libexec", filepath.Base(binary)))
	}
	return out
}

// ApacheMissingModules returns the required module names that are absent from mods
// (either not listed or pointing at a file that does not exist). A module statically
// compiled into the httpd/apache2 executable at one of binaries (Debian/Ubuntu build
// log_config and unixd in, for example) is not missing; binaries may be empty.
func ApacheMissingModules(mods []ApacheModule, binaries ...string) []string {
	have := map[string]bool{}
	for _, m := range mods {
		if m.File == "" || isFile(m.File) {
			have[m.Name] = true
		}
	}
	missing := []string{}
	for _, n := range ApacheModuleNames() {
		if !have[n+"_module"] {
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 || len(binaries) == 0 {
		return modNameList(missing)
	}
	// Only inspect the executables when a shared module is actually absent: they are
	// large files and this runs on every configuration load.
	builtin := map[string]bool{}
	for _, b := range binaries {
		for n := range apacheBuiltinModules(b) {
			builtin[n] = true
		}
	}
	out := make([]string, 0, len(missing))
	for _, n := range missing {
		if !builtin[n] {
			out = append(out, n)
		}
	}
	return modNameList(out)
}

func modNameList(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, "mod_"+n+".so")
	}
	return out
}

// apacheBuiltinModules returns the module base names statically linked into the ELF
// httpd/apache2 executable at binary, detected by its exported "<name>_module" symbols.
// An unreadable or non-ELF path (for example a launcher shell script) yields an empty
// set.
func apacheBuiltinModules(binary string) map[string]bool {
	out := map[string]bool{}
	if binary == "" {
		return out
	}
	f, err := elf.Open(binary)
	if err != nil {
		return out
	}
	defer f.Close()
	syms, err := f.DynamicSymbols()
	if err != nil {
		return out
	}
	for _, s := range syms {
		if strings.HasSuffix(s.Name, "_module") {
			out[strings.TrimSuffix(s.Name, "_module")] = true
		}
	}
	return out
}

// legacyRuntime describes data/runtime/<id>/bundle.json left behind by builds that used
// to embed third-party components. Its directories are valid local installs.
type legacyRuntime struct {
	SVNDir       string `json:"svn_dir"`
	ApacheRoot   string `json:"apache_root"`
	ApacheBinary string `json:"apache_binary"`
}

// runnable reports whether the program at bin starts successfully (exit code 0) with the given args.
func runnable(bin string, args ...string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, args...).Run() == nil
}

// DiscoverLocalRuntime looks for Subversion/Apache already unpacked under
// <data_dir>/runtime/<id>/ so an upgraded installation keeps working without the
// embedded bundle. Only runnable copies are adopted. It returns the svn bin dir and
// the apache installation root.
func DiscoverLocalRuntime(dataDir string) (svnBinDir, apacheRoot string) {
	base := filepath.Join(dataDir, "runtime")
	if !dirExists(base) {
		return "", ""
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(base, e.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "bundle.json"))
		if err != nil {
			continue
		}
		var m legacyRuntime
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if svnBinDir == "" && m.SVNDir != "" {
			p := filepath.Join(dir, filepath.FromSlash(m.SVNDir))
			if admin := filepath.Join(p, exeFile("svnadmin")); isFile(admin) && runnable(admin, "--version", "--quiet") {
				svnBinDir = p
			}
		}
		if apacheRoot == "" && m.ApacheRoot != "" {
			p := filepath.Join(dir, filepath.FromSlash(m.ApacheRoot))
			if b := findApacheBinary(p); b != "" && runnable(b, "-v") {
				apacheRoot = p
			}
		}
		if svnBinDir != "" && apacheRoot != "" {
			break
		}
	}
	return svnBinDir, apacheRoot
}

// AdoptLocalRuntime fills empty component paths from a previously unpacked runtime.
// Explicit user settings always win.
func AdoptLocalRuntime(c *Config) {
	svnDir, apacheRoot := DiscoverLocalRuntime(c.Storage.DataDir)
	if strings.TrimSpace(c.SVN.BinDir) == "" && svnDir != "" {
		c.SVN.BinDir = svnDir
	}
	if c.Apache.Mode == "managed" {
		if strings.TrimSpace(c.Apache.ServerRoot) == "" && apacheRoot != "" {
			c.Apache.ServerRoot = apacheRoot
		}
		c.Apache = ResolveApache(c.Apache)
	}
}
