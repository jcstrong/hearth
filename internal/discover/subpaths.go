package discover

// SubPaths are the pages a scan asks for under a port whose root answered
// HTTP but not with a web page: services whose root is an API and whose page
// sits at a fixed path. They are tried in order and the first that answers
// with a page is the service's page; its path then belongs to every address
// the service is given.
//
//   - /ui/: the dashboard of a mihomo / Clash controller (its external-ui);
//   - /dashboard/: the Traefik dashboard.
var SubPaths = []string{"/ui/", "/dashboard/"}
