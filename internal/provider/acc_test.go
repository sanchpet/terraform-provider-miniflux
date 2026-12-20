package provider

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	miniflux "miniflux.app/v2/client"
)

const testPassword = "test-password"

var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"miniflux": providerserver.NewProtocol6WithError(New("test")()),
}

// shared is the instance used by every test that does not wipe the database.
var shared = instance{project: fmt.Sprintf("tfacc-miniflux-%d", os.Getpid())}

func TestMain(m *testing.M) {
	code := m.Run()
	if err := shared.remove(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

// instance is a disposable Miniflux with its own Postgres.
type instance struct {
	project  string
	start    sync.Once
	started  bool
	startErr error
	port     int
	endpoint string
}

func (i *instance) compose(args ...string) (string, error) {
	args = append([]string{"compose", "-p", i.project, "-f", "testdata/compose.yaml"}, args...)
	cmd := exec.Command("docker", args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("MINIFLUX_PORT=%d", i.port))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

func (i *instance) up(t *testing.T) {
	t.Helper()
	i.start.Do(func() {
		i.started = true
		if i.port, i.startErr = freePort(); i.startErr == nil {
			i.endpoint = fmt.Sprintf("http://127.0.0.1:%d", i.port)
			i.startErr = i.waitReady()
		}
	})
	if i.startErr != nil {
		t.Fatal(i.startErr)
	}
}

func (i *instance) waitReady() error {
	_, err := i.compose("up", "-d", "--wait", "--quiet-pull")
	return err
}

// freePort picks the host port up front: one assigned by Docker would change on
// the restart in wipe.
func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// wipe drops the database and starts Miniflux on an empty one.
func (i *instance) wipe() error {
	for _, args := range [][]string{
		{"stop", "miniflux"},
		{"exec", "-T", "postgres", "dropdb", "-U", "miniflux", "--maintenance-db=postgres", "--force", "miniflux"},
		{"exec", "-T", "postgres", "createdb", "-U", "miniflux", "--maintenance-db=postgres", "miniflux"},
	} {
		if _, err := i.compose(args...); err != nil {
			return err
		}
	}
	return i.waitReady()
}

func (i *instance) remove() error {
	if !i.started {
		return nil
	}
	_, err := i.compose("down", "-v")
	return err
}

// account is a Miniflux user with the provider block that authenticates as it.
type account struct {
	client   *miniflux.Client
	username string
	provider string
}

func (i *instance) account(username string) *account {
	return &account{
		client:   miniflux.NewClient(i.endpoint, username, testPassword),
		username: username,
		provider: fmt.Sprintf("provider \"miniflux\" {\n  endpoint = %q\n  username = %q\n  password = %q\n}\n",
			i.endpoint, username, testPassword),
	}
}

var accountSeq atomic.Int64

// newAccount isolates a test: a new user starts with the category "All" only,
// exactly like a fresh instance.
func newAccount(t *testing.T) *account {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC=1 and Docker")
	}
	shared.up(t)
	username := fmt.Sprintf("user%d", accountSeq.Add(1))
	if _, err := miniflux.NewClient(shared.endpoint, "admin", testPassword).CreateUser(username, testPassword, false); err != nil {
		t.Fatal(err)
	}
	return shared.account(username)
}

// onlyDefaults is the state a destroyed configuration must leave behind.
func (a *account) onlyDefaults(*terraform.State) error {
	categories, err := a.client.Categories()
	if err != nil {
		return err
	}
	feeds, err := a.client.Feeds()
	if err != nil {
		return err
	}
	if len(categories) != 1 || categories[0].Title != "All" || len(feeds) != 0 {
		return fmt.Errorf("left behind: %d categories, %d feeds", len(categories), len(feeds))
	}
	return nil
}

func (a *account) category(t *testing.T, title string) *miniflux.Category {
	t.Helper()
	categories, err := a.client.Categories()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range categories {
		if c.Title == title {
			return c
		}
	}
	t.Fatalf("no category %q", title)
	return nil
}

func (a *account) feed(t *testing.T, url string) *miniflux.Feed {
	t.Helper()
	feeds, err := a.client.Feeds()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range feeds {
		if f.FeedURL == url {
			return f
		}
	}
	t.Fatalf("no feed %q", url)
	return nil
}

func (a *account) addFeed(t *testing.T, url string, categoryID int64) int64 {
	t.Helper()
	id, err := a.client.CreateFeed(&miniflux.FeedCreationRequest{FeedURL: url, CategoryID: categoryID})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// feedServer publishes /feed/<name>, and /moved/<name> which redirects to it.
type feedServer struct {
	base string
	down sync.Map
}

func newFeedServer(t *testing.T) *feedServer {
	t.Helper()
	s := &feedServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /feed/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if _, down := s.down.Load(name); down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Feed %[1]s</title><link>%[2]s/</link>`+
			`<item><title>First</title><link>%[2]s/%[1]s/1</link><guid>%[1]s-1</guid></item></channel></rss>`, name, s.base)
	})
	mux.HandleFunc("GET /moved/{name}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/feed/"+r.PathValue("name"), http.StatusMovedPermanently)
	})

	// On Linux the container reaches the host over the bridge, so listen everywhere.
	// Elsewhere Docker forwards to the loopback, where macOS would let another
	// process take over the port of a wildcard listener.
	address := "127.0.0.1:0"
	if runtime.GOOS == "linux" {
		address = "0.0.0.0:0"
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: mux}}
	server.Start()
	t.Cleanup(server.Close)
	s.base = fmt.Sprintf("http://host.docker.internal:%d", listener.Addr().(*net.TCPAddr).Port)
	return s
}

func (s *feedServer) feed(name string) string  { return s.base + "/feed/" + name }
func (s *feedServer) moved(name string) string { return s.base + "/moved/" + name }
