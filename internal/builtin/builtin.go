// Package builtin holds Hearth's own apps — the machine status and the
// containers — the way the binary ships them: their names, the size pages
// they declare and the HTML behind those, and their icons. It depends on
// nothing else in the repository; the service layer reads it, and the widget
// proxy and the page routes serve the files out of it.
//
// The pages are plain HTML with nothing built ahead of time. A size page is
// one file for every size of its declaration and is asked with ?size=,
// &device= and &mode=, like the page an app serves itself; the full page is
// the app's index.html. Each official app also has a data endpoint,
// /apps/<id>/api/metrics, which the service layer answers.
package builtin

import (
	"embed"
	"io/fs"
	"slices"
)

// The official apps, by the id of their row and of their routes.
const (
	SystemID     = "system"
	ContainersID = "containers"
)

// Widget is one size page an official app ships.
type Widget struct {
	Name  string   // the name in its declaration and in /w/<app>/<name>
	Sizes []string // s, m, l, xl; the icon size has no page
}

// App is one official app as the binary ships it.
type App struct {
	ID          string
	Name        string
	Description string
	Widgets     []Widget
}

// apps is what the binary ships, in the order the home screen lists them.
var apps = []App{
	{
		ID: SystemID, Name: "机器状态", Description: "这台机器的处理器、内存、磁盘与网络",
		Widgets: []Widget{{Name: "overview", Sizes: []string{"s", "m", "l", "xl"}}},
	},
	{
		ID: ContainersID, Name: "容器", Description: "这台机器上的 Docker 容器，只读",
		Widgets: []Widget{{Name: "summary", Sizes: []string{"m", "l"}}},
	},
}

//go:embed pages
var pages embed.FS

// Apps lists the official apps.
func Apps() []App { return slices.Clone(apps) }

// Lookup is the official app of an id; false for any other.
func Lookup(id string) (App, bool) {
	if i := slices.IndexFunc(apps, func(a App) bool { return a.ID == id }); i >= 0 {
		return apps[i], true
	}
	return App{}, false
}

// Known reports whether id is an official app's.
func Known(id string) bool {
	_, ok := Lookup(id)
	return ok
}

// IsDefaultName reports whether name matches the built-in default name of app id.
func IsDefaultName(id, name string) bool {
	a, ok := Lookup(id)
	return ok && a.Name == name
}

// IsDefaultDesc reports whether desc matches the built-in default description of app id.
func IsDefaultDesc(id, desc string) bool {
	a, ok := Lookup(id)
	return ok && a.Description == desc
}

// IconRef is the icon reference of an official app's default icon, for
// icon.src: the front end draws it from the theme's tokens.
func IconRef(id string) string { return "builtin:" + id }

// FullPage is the HTML of an app's full page, /apps/<id>/.
func FullPage(id string) (fs.FS, string, bool) {
	return page("pages/" + id + "/index.html")
}

// WidgetPage is the HTML of one size page, /w/<id>/<name>.
func WidgetPage(id, name string) (fs.FS, string, bool) {
	return page("pages/" + id + "/w/" + name + ".html")
}

func page(name string) (fs.FS, string, bool) {
	if !fs.ValidPath(name) {
		return nil, "", false
	}
	if _, err := fs.Stat(pages, name); err != nil {
		return nil, "", false
	}
	return pages, name, true
}
