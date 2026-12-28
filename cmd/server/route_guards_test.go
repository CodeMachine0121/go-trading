package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// guardLabels names every middleware by what it guards. Moving or renaming a middleware changes only this table;
// the recorded guards of the routes stay as they are.
var guardLabels = map[string]string{
	"server.(*CorsMiddleware).Handle":                                            "cors",
	"requestadmission.(*RequestBodyLimitMiddleware).Handle":                      "body-limit",
	"requestadmission.(*RequestRateLimitMiddleware).Handle":                      "request-rate",
	"requestadmission.(*RequestRateLimitMiddleware).HandleCredentialRequest":     "credential-rate",
	"requestadmission.(*RequestRateLimitMiddleware).HandleConnectorTokenRequest": "token-rate",
	"requestadmission.(*RequestRateLimitMiddleware).HandleIntrospectionRequest":  "introspection-rate",
	"requestadmission.(*LiveStreamLimitMiddleware).Handle":                       "live-stream",
	"user.(*AuthenticationMiddleware).Handle":                                    "sign-in",
	"user.(*AuthenticationMiddleware).HandleWebSignIn":                           "web-sign-in",
	"user.(*AuthenticationMiddleware).HandleAdministrator":                       "administrator",
}

const unknownPath = "/a-path-nobody-mounted"

// mountedRoute is one request's way through the real engine: its guards in order of execution, then its handler.
type mountedRoute struct {
	method       string
	path         string
	matchedPath  string
	handlerNames []string
}

// functionName drops the package path and the suffix Go gives a method value.
func functionName(handlerName string) string {
	return strings.TrimSuffix(handlerName[strings.LastIndex(handlerName, "/")+1:], "-fm")
}

// guards turns the middleware names into labels; an unknown middleware fails the test instead of being skipped.
func (m mountedRoute) guards(t *testing.T, middlewareNames []string) []string {
	t.Helper()
	labels := make([]string, 0, len(middlewareNames))
	for _, middlewareName := range middlewareNames {
		label, isKnown := guardLabels[functionName(middlewareName)]
		require.True(t, isKnown, "unknown middleware %s on %s %s", middlewareName, m.method, m.path)
		labels = append(labels, label)
	}

	return labels
}

// walkMountedRoutes sends one request per route, and one to an unknown path, through an engine whose first middleware
// notes the chain and aborts, so no guard and no handler runs.
func walkMountedRoutes(t *testing.T) (routes []mountedRoute, unknown mountedRoute) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	observed := mountedRoute{}
	engine.Use(func(context *gin.Context) {
		observed = mountedRoute{matchedPath: context.FullPath(), handlerNames: context.HandlerNames()[1:]}
		context.Abort()
	})
	mountProgram(t, engine)

	walk := func(method string, path string) mountedRoute {
		observed = mountedRoute{}
		requestMounted(engine, method, routeParameter.ReplaceAllString(path, "1"), "")
		observed.method, observed.path = method, path

		return observed
	}
	for _, route := range engine.Routes() {
		walked := walk(route.Method, route.Path)
		require.Equal(t, route.Path, walked.matchedPath, "%s %s was answered by another route", route.Method, route.Path)
		routes = append(routes, walked)
	}
	slices.SortFunc(routes, func(left mountedRoute, right mountedRoute) int {
		return strings.Compare(left.path+" "+left.method, right.path+" "+right.method)
	})

	return routes, walk(http.MethodGet, unknownPath)
}

// assertGolden compares with the recorded file; UPDATE_GOLDEN rewrites it, except in CI, which must not approve its own
// change.
func assertGolden(t *testing.T, fileName string, lines []string) {
	t.Helper()
	goldenPath := filepath.Join("testdata", fileName)
	actual := strings.Join(lines, "\n") + "\n"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.Empty(t, os.Getenv("CI"), "UPDATE_GOLDEN must not be set in CI")
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(goldenPath, []byte(actual), 0o600))
	}

	expected, err := os.ReadFile(goldenPath)
	require.NoError(t, err)
	assert.Equal(t, string(expected), actual)
}

// The recorded guards are frozen: a refactor that has to edit them has changed who may reach a route.
func TestRegisteredFeatures_EveryRouteKeepsItsGuardsInOrder(t *testing.T) {
	routes, unknown := walkMountedRoutes(t)

	lines := []string{}
	for _, route := range routes {
		middlewareNames := route.handlerNames[:len(route.handlerNames)-1]
		lines = append(lines, fmt.Sprintf("%s %s | %s",
			route.method, route.path, strings.Join(route.guards(t, middlewareNames), " > ")))
	}
	lines = append(lines, "(unknown path) | "+strings.Join(unknown.guards(t, unknown.handlerNames), " > "))

	assertGolden(t, "route_guards.golden.txt", lines)
}

// The recorded handlers may be edited by a commit that renames one; the reviewer reads the pairs.
func TestRegisteredFeatures_EveryRouteReachesItsOwnHandler(t *testing.T) {
	routes, _ := walkMountedRoutes(t)

	lines := []string{}
	for _, route := range routes {
		_, handler, _ := strings.Cut(functionName(route.handlerNames[len(route.handlerNames)-1]), ".")
		handler = strings.NewReplacer("(*", "", ")", "").Replace(handler)
		lines = append(lines, fmt.Sprintf("%s %s | %s", route.method, route.path, handler))
	}

	assertGolden(t, "route_handlers.golden.txt", lines)
}

// A label alone does not prove that the guard refuses, so every route that needs a sign-in is asked without one. Each
// request comes from an address of its own, or the rate limit would answer in place of the guard.
func TestRegisteredFeatures_EveryGuardedRouteRefusesAMissingSignIn(t *testing.T) {
	routes, _ := walkMountedRoutes(t)
	engine := newMountedEngine(t)

	refusedRouteCount := 0
	for _, route := range routes {
		guards := route.guards(t, route.handlerNames[:len(route.handlerNames)-1])
		if !slices.ContainsFunc(guards, func(guard string) bool {
			return guard == "sign-in" || guard == "web-sign-in" || guard == "administrator"
		}) {
			continue
		}

		refusedRouteCount++
		clientAddress := fmt.Sprintf("10.0.%d.%d:40000", refusedRouteCount/200, refusedRouteCount%200+1)
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			request := httptest.NewRequest(route.method, routeParameter.ReplaceAllString(route.path, "1"), nil)
			request.RemoteAddr = clientAddress
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
		})
	}

	assert.Equal(t, 128, refusedRouteCount)
}
