package routemap

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func paths(t *testing.T, dir, fw string) Map {
	t.Helper()
	m, err := Extract(dir, fw)
	if err != nil {
		t.Fatalf("%s: %v", fw, err)
	}
	return m
}

func TestGoRouter(t *testing.T) {
	dir := write(t, map[string]string{"lib/router.dart": `
import 'package:go_router/go_router.dart';

// GoRoute(path: '/commented-out') stays out
final router = GoRouter(
  initialLocation: '/',
  routes: [
    GoRoute(path: '/', builder: (c, s) => const Home(), routes: [
      GoRoute(path: 'product/:id', builder: (c, s) => Product(id: s.pathParameters['id']!)),
      GoRoute(
        name: 'cart',
        path: "cart",
        builder: (context, state) => const Cart(),
      ),
    ]),
    ShellRoute(
      builder: (c, s, child) => Shell(child: child),
      routes: [
        GoRoute(path: '/account', builder: (c, s) => const Account(), routes: [
          GoRoute(path: 'orders/:orderId', builder: (c, s) => const Order()),
        ]),
      ],
    ),
    StatefulShellRoute.indexedStack(branches: [
      StatefulShellBranch(routes: [GoRoute(path: '/sale', builder: (c, s) => const Sale())]),
    ]),
  ],
);
`, "lib/router.g.dart": `GoRoute(path: '/generated')`})
	m := paths(t, dir, "flutter")
	want := []string{"/", "/account", "/account/orders/:orderId", "/cart", "/product/:id", "/sale"}
	if m.Source != "go_router" || !reflect.DeepEqual(m.Paths(), want) {
		t.Fatalf("got %s %v, want %v", m.Source, m.Paths(), want)
	}
	if m.Routes[4].Path != "/product/:id" || m.Routes[4].File != "lib/router.dart:9" {
		t.Errorf("file: %+v", m.Routes)
	}
	for path, open := range map[string]bool{"/product/42": true, "/product": false, "/products/42": false, "/account/orders/9": true, "/": true, "/CART": true, "/cart/x": false} {
		if m.Open(path) != open {
			t.Errorf("%s: open %v, want %v", path, !open, open)
		}
	}
}

func TestAutoRoute(t *testing.T) {
	dir := write(t, map[string]string{"lib/app_router.dart": `
@AutoRouterConfig()
class AppRouter extends RootStackRouter {
  @override
  List<AutoRoute> get routes => [
    AutoRoute(page: HomeRoute.page, path: '/', initial: true),
    AutoRoute(page: ShopRoute.page, path: '/shop', children: [
      AutoRoute(page: ItemRoute.page, path: 'item/:itemId'),
      RedirectRoute(path: '', redirectTo: 'item/1'),
    ]),
    CustomRoute(page: HelpRoute.page, path: '/help/*'),
    AutoRoute(page: NoPathRoute.page),
  ];
}
`})
	m := paths(t, dir, "flutter")
	want := []string{"/", "/help/*", "/shop", "/shop/item/:itemId"}
	if m.Source != "auto_route" || !reflect.DeepEqual(m.Paths(), want) {
		t.Fatalf("got %s %v", m.Source, m.Paths())
	}
	if !m.Open("/help/returns/how") || !m.Open("/shop/item/7") || m.Open("/item/7") {
		t.Fatal("matching")
	}
}

func TestReactNavigation(t *testing.T) {
	dir := write(t, map[string]string{"src/navigation/linking.ts": `
import { LinkingOptions } from '@react-navigation/native'

export const linking: LinkingOptions<RootParams> = {
  prefixes: ['https://go.shop.example', 'shop://'],
  config: {
    screens: {
      Home: '',
      Product: 'product/:id',
      Account: {
        path: 'account',
        screens: {
          Orders: 'orders',
          Order: { path: 'orders/:orderId', parse: { orderId: Number } },
        },
      },
      NotFound: '*',
    },
  },
}
`, "node_modules/x/index.js": `const linking = { prefixes: [], config: { screens: { Nope: 'nope' } } }`})
	m := paths(t, dir, "react-native")
	want := []string{"/", "/*", "/account", "/account/orders", "/account/orders/:orderId", "/product/:id"}
	if m.Source != "react_navigation" || !reflect.DeepEqual(m.Paths(), want) {
		t.Fatalf("got %v", m.Paths())
	}
}

func TestExpoRouter(t *testing.T) {
	dir := write(t, map[string]string{
		"package.json":                 `{"dependencies":{"expo":"~54.0.0","expo-router":"~6.0.0"}}`,
		"app/_layout.tsx":              `export default function Layout() {}`,
		"app/index.tsx":                ``,
		"app/(tabs)/_layout.tsx":       ``,
		"app/(tabs)/sale.tsx":          ``,
		"app/product/[id].tsx":         ``,
		"app/help/[...slug].tsx":       ``,
		"app/+not-found.tsx":           ``,
		"app/api/stock+api.ts":         ``,
		"app/account/orders/index.tsx": ``,
	})
	m := paths(t, dir, "expo")
	want := []string{"/", "/account/orders", "/help/*", "/product/:id", "/sale"}
	if m.Source != "expo_router" || !reflect.DeepEqual(m.Paths(), want) {
		t.Fatalf("got %v", m.Paths())
	}
}

func TestAndroid(t *testing.T) {
	dir := write(t, map[string]string{
		"app/src/main/AndroidManifest.xml": `<manifest><application><activity android:name=".Main">
  <intent-filter android:autoVerify="true">
    <data android:scheme="https" android:host="go.shop.example" />
  </intent-filter>
  <intent-filter>
    <data android:scheme="https" android:host="shop.example" android:pathPrefix="/product/" />
    <data android:path="/cart" />
    <data android:pathPattern="/help/.*" />
  </intent-filter></activity></application></manifest>`,
		"app/src/main/res/navigation/nav_graph.xml": `<navigation><fragment android:id="@+id/order"><deepLink app:uri="https://shop.example/orders/{orderId}" /></fragment></navigation>`,
	})
	m := paths(t, dir, "android")
	want := []string{"/cart", "/help/*", "/orders/:orderId", "/product/*"}
	if !reflect.DeepEqual(m.Paths(), want) {
		t.Fatalf("got %v", m.Paths())
	}
	if !m.Open("/product/42/reviews") || m.Open("/products") {
		t.Fatal("prefix matching")
	}
}

func TestSwift(t *testing.T) {
	dir := write(t, map[string]string{"Shop/Router.swift": `
import SwiftUI
struct Root: View {
  var body: some View {
    Home().onOpenURL { url in
      switch url.pathComponents.dropFirst().first {
      case "product": open(.product(url.lastPathComponent))
      case "cart": open(.cart)
      default: break
      }
      if url.path.hasPrefix("/account/orders") { open(.orders) }
      print("https://example.com") // not a path
    }
  }
}`, "Shop/Other.swift": `let s = "/not-a-handler"`})
	m := paths(t, dir, "ios")
	want := []string{"/account/orders/*", "/cart/*", "/product/*"}
	if !reflect.DeepEqual(m.Paths(), want) {
		t.Fatalf("got %v", m.Paths())
	}
}

func TestNothingFound(t *testing.T) {
	_, err := Extract(write(t, map[string]string{"lib/main.dart": `void main() {}`}), "flutter")
	if err == nil || !strings.Contains(err.Error(), "send the screens' paths yourself") {
		t.Fatal(err)
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{"product/:id": "/product/:id", "/product/{id}/": "/product/:id", "/p/[id]": "/p/:id", "/help/**": "/help/*",
		"/a/:rest*": "/a/*", "/q?x=1": "/q", "/opt/:id?": "/opt/:id", "": "/", "/x#frag": "/x"} {
		if got := Normalize(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// DL-38: the screen a path opens, its values, and where a renamed screen's links can go
func TestMoveHelpers(t *testing.T) {
	m := Map{Routes: []Route{{Path: "/product/:id"}, {Path: "/product/sale"}, {Path: "/help", Prefix: true}}}
	if r, ok := m.Best("/product/sale"); !ok || r.Path != "/product/sale" {
		t.Errorf("best literal: %v", r)
	}
	if r, ok := m.Best("/help/returns"); !ok || r.Key() != "/help/*" {
		t.Errorf("best prefix: %v %s", r, r.Key())
	}
	vals, rest, ok := Params("/product/:id", "/product/42")
	if !ok || vals["id"] != "42" || rest != "" {
		t.Errorf("params: %v %q", vals, rest)
	}
	if _, _, ok := Params("/product/:id", "/product/42/reviews"); ok {
		t.Error("longer path matched")
	}
	if p, err := Fill("/item/:id", vals, ""); err != nil || p != "/item/42" {
		t.Errorf("fill: %s %v", p, err)
	}
	if _, err := Fill("/item/:sku", vals, ""); err == nil || !strings.Contains(err.Error(), ":sku") {
		t.Errorf("fill missing: %v", err)
	}
	_, rest, _ = Params("/docs/*", "/docs/a/b")
	if p, _ := Fill("/help/*", nil, rest); p != "/help/a/b" {
		t.Errorf("fill rest: %s", p)
	}
	for from, want := range map[string]string{"/product/:id": "/products/:id", "/cart": "/basket", "/sale/:campaign": "/promo/:campaign"} {
		if got := Closest(Route{Path: from}, []string{"/products/:id", "/promo/:campaign", "/settings"}); got != want && want != "/basket" {
			t.Errorf("closest %s: %q want %q", from, got, want)
		}
	}
	if got := Closest(Route{Path: "/cart"}, []string{"/products/:id", "/promo/:campaign"}); got != "" {
		t.Errorf("nothing close to /cart: %q", got)
	}
}
