package cli

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var middlewareColumns = []string{"NAME", "TYPE", "SETTINGS"}

func middlewareRow(m platform.Middleware) []string {
	settings := ""
	switch {
	case m.BasicAuth != nil:
		settings = "user " + m.BasicAuth.Username
	case m.StripPrefix != nil:
		settings = strings.Join(m.StripPrefix.Prefixes, ",")
	case m.RedirectScheme != nil:
		settings = "to " + m.RedirectScheme.Scheme
	case m.RedirectRegex != nil:
		settings = m.RedirectRegex.Regex + " -> " + m.RedirectRegex.Replacement
	case m.IPAllowList != nil:
		settings = strings.Join(m.IPAllowList.SourceRanges, ",")
	case m.RateLimit != nil:
		settings = fmt.Sprintf("%d requests in %d s, %d at once", m.RateLimit.Average, max(m.RateLimit.PeriodSeconds, 1), cmp.Or(m.RateLimit.Burst, m.RateLimit.Average))
	case m.Headers != nil:
		settings = headersText(m.Headers)
	case m.Compress != nil && m.Compress.MinResponseBodyBytes != nil:
		settings = fmt.Sprintf("from %d bytes", *m.Compress.MinResponseBodyBytes)
	}
	return []string{m.Name, m.Type, settings}
}

// headersText tells in a line what a headers middleware sets.
func headersText(h *platform.Headers) string {
	var parts []string
	for _, side := range []struct {
		what    string
		headers []platform.Header
	}{{"request", h.Request}, {"response", h.Response}} {
		for _, header := range side.headers {
			if header.Value == "" {
				parts = append(parts, side.what+" -"+header.Name)
			} else {
				parts = append(parts, side.what+" "+header.Name)
			}
		}
	}
	if h.CORS != nil {
		parts = append(parts, "CORS for "+strings.Join(h.CORS.AllowOrigins, ","))
	}
	if s := h.Security; s != nil {
		if s.HSTSSeconds > 0 {
			parts = append(parts, fmt.Sprintf("HSTS %d s", s.HSTSSeconds))
		}
		for _, one := range []struct {
			name string
			set  bool
		}{{"frame options", s.FrameOptions != nil}, {"nosniff", s.ContentTypeNosniff}, {"referrer policy", s.ReferrerPolicy != nil},
			{"content security policy", s.ContentSecurityPolicy != nil}, {"permissions policy", s.PermissionsPolicy != nil}} {
			if one.set {
				parts = append(parts, one.name)
			}
		}
	}
	return strings.Join(parts, ", ")
}

// headerFlags are the flags of a headers middleware.
type headerFlags struct {
	request, response                         []string
	cors                                      platform.CORS
	corsMaxAge                                int
	security                                  platform.SecurityHeaders
	frameOptions, referrer, content, features string
}

var headerFlagNames = []string{"request-header", "response-header",
	"cors-origin", "cors-method", "cors-header", "cors-expose-header", "cors-credentials", "cors-max-age",
	"hsts", "hsts-subdomains", "hsts-preload", "frame-options", "nosniff", "referrer-policy", "content-security-policy", "permissions-policy"}

func (f *headerFlags) register(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringArrayVar(&f.request, "request-header", nil, "set a header of the request, Name=value; an empty value removes it (repeatable)")
	flags.StringArrayVar(&f.response, "response-header", nil, "set a header of the answer, Name=value; an empty value removes it (repeatable)")
	flags.StringSliceVar(&f.cors.AllowOrigins, "cors-origin", nil, "site whose pages may read the answers, e.g. https://www.example.com or * (repeatable)")
	flags.StringSliceVar(&f.cors.AllowMethods, "cors-method", nil, "with --cors-origin: method they may use (repeatable)")
	flags.StringSliceVar(&f.cors.AllowHeaders, "cors-header", nil, "with --cors-origin: header they may send (repeatable)")
	flags.StringSliceVar(&f.cors.ExposeHeaders, "cors-expose-header", nil, "with --cors-origin: header of the answer they may read (repeatable)")
	flags.BoolVar(&f.cors.AllowCredentials, "cors-credentials", false, "with --cors-origin: let them send cookies")
	flags.IntVar(&f.corsMaxAge, "cors-max-age", 0, "with --cors-origin: seconds a browser may keep the permission")
	flags.IntVar(&f.security.HSTSSeconds, "hsts", 0, "seconds browsers use only https for the host")
	flags.BoolVar(&f.security.HSTSIncludeSubdomains, "hsts-subdomains", false, "with --hsts: for its subdomains too")
	flags.BoolVar(&f.security.HSTSPreload, "hsts-preload", false, "with --hsts: allow browsers to list the host; hard to undo")
	flags.StringVar(&f.frameOptions, "frame-options", "", "who may show the site in a frame: deny or sameorigin")
	flags.BoolVar(&f.security.ContentTypeNosniff, "nosniff", false, "keep browsers from guessing the type of an answer")
	flags.StringVar(&f.referrer, "referrer-policy", "", "value of Referrer-Policy")
	flags.StringVar(&f.content, "content-security-policy", "", "value of Content-Security-Policy")
	flags.StringVar(&f.features, "permissions-policy", "", "value of Permissions-Policy")
}

func headerPairs(flag string, pairs []string) ([]platform.Header, error) {
	out := make([]platform.Header, 0, len(pairs))
	for _, pair := range pairs {
		name, value, found := strings.Cut(pair, "=")
		if !found || name == "" {
			return nil, usagef("--%s takes Name=value, got %q", flag, pair)
		}
		out = append(out, platform.Header{Name: name, Value: value})
	}
	return out, nil
}

func (f *headerFlags) headers(cmd *cobra.Command) (*platform.Headers, error) {
	if err := needs(cmd, "cors-origin", "cors-method", "cors-header", "cors-expose-header", "cors-credentials", "cors-max-age"); err != nil {
		return nil, err
	}
	if err := needs(cmd, "hsts", "hsts-subdomains", "hsts-preload"); err != nil {
		return nil, err
	}
	if err := positive(cmd, "hsts"); err != nil {
		return nil, err
	}
	out := &platform.Headers{}
	var err error
	if out.Request, err = headerPairs("request-header", f.request); err != nil {
		return nil, err
	}
	if out.Response, err = headerPairs("response-header", f.response); err != nil {
		return nil, err
	}
	if changed(cmd, "cors-origin") {
		if cmd.Flags().Changed("cors-max-age") {
			f.cors.MaxAgeSeconds = &f.corsMaxAge
		}
		out.CORS = &f.cors
	}
	if !changed(cmd, "hsts", "frame-options", "nosniff", "referrer-policy", "content-security-policy", "permissions-policy") {
		return out, nil
	}
	out.Security = &f.security
	if cmd.Flags().Changed("frame-options") {
		word, err := oneOf("--frame-options", f.frameOptions, "DENY", "SAMEORIGIN")
		if err != nil {
			return nil, err
		}
		out.Security.FrameOptions = &word
	}
	for _, policy := range []struct {
		flag  string
		value *string
		into  **string
	}{{"referrer-policy", &f.referrer, &f.security.ReferrerPolicy}, {"content-security-policy", &f.content, &f.security.ContentSecurityPolicy},
		{"permissions-policy", &f.features, &f.security.PermissionsPolicy}} {
		if cmd.Flags().Changed(policy.flag) {
			*policy.into = policy.value
		}
	}
	return out, nil
}

func (a *app) middlewareCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "middleware", Aliases: []string{"middlewares"}, Short: "Change requests on their way through an ingress route"}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List middlewares",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			items, err := client.ListMiddlewares(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(items))
			for _, m := range items {
				rows = append(rows, middlewareRow(m))
			}
			return a.print(cmd, output.View{Data: items, Columns: middlewareColumns, Rows: rows, Empty: "No middlewares yet."})
		}),
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "get <middleware>",
		Short: "Show a middleware",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			m, err := client.GetMiddleware(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: m, Columns: middlewareColumns, Rows: [][]string{middlewareRow(*m)}})
		}),
	})

	var user, scheme, regex, replacement string
	var prefixes []string
	var permanent, compress bool
	var ranges []string
	var limit platform.RateLimit
	var minBytes int
	var headers headerFlags
	create := &cobra.Command{
		Use:   "create <middleware> (--basic-auth-user <user> | --strip-prefix <prefix> | --redirect-scheme <scheme> | --redirect-regex <regex> --replacement <url> | --allow-ip <range> | --rate-limit <requests> | --compress | <header flags>)",
		Short: "Create a middleware",
		Long: `Create a middleware of one kind:

  --basic-auth-user    ask for a user name and a password; the password is
                       read from standard input, never from the command line
  --strip-prefix       remove a prefix from the path before forwarding
  --redirect-scheme    redirect to another scheme, usually https
  --redirect-regex     redirect URLs that match to --replacement
  --allow-ip           let only these addresses through; others get 403. For a
                       host behind another proxy that is the proxy's address
  --rate-limit         how many requests one address may make in --period
                       seconds, and --burst at once; the rest get 429
  --compress           compress answers for browsers that accept it
  header flags         --request-header and --response-header set or remove
                       headers, --cors-... say which other sites may read the
                       answers, and --hsts, --frame-options, --nosniff and the
                       -policy flags set protective headers; any of them
                       together. Whoever can see the middleware can read the
                       values: they are no place for a secret

  printf '%s' "$PASSWORD" | rso middleware create staff --basic-auth-user ada
  rso middleware create strip-api --strip-prefix /api
  rso middleware create office --allow-ip 198.51.100.0/24
  rso middleware create slow --rate-limit 100 --period 60 --burst 20
  rso middleware create safe --hsts 31536000 --nosniff --response-header Server=`,
		Args: cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			chosen := 0
			for _, given := range []bool{user != "", len(prefixes) > 0, scheme != "", regex != "",
				cmd.Flags().Changed("allow-ip"), cmd.Flags().Changed("rate-limit"), compress, changed(cmd, headerFlagNames...)} {
				if given {
					chosen++
				}
			}
			if chosen != 1 {
				return usagef("give exactly one of --basic-auth-user, --strip-prefix, --redirect-scheme, --redirect-regex, --allow-ip, --rate-limit, --compress and the header flags")
			}
			if err := needs(cmd, "rate-limit", "period", "burst"); err != nil {
				return err
			}
			if err := needs(cmd, "compress", "compress-min-bytes"); err != nil {
				return err
			}
			if err := positive(cmd, "rate-limit", "period", "burst"); err != nil {
				return err
			}
			in := platform.Middleware{Name: args[0]}
			switch {
			case user != "":
				password, err := a.readAll()
				if err != nil {
					return err
				}
				if password = strings.TrimRight(password, "\r\n"); password == "" {
					return usagef("no password on standard input")
				}
				in.Type, in.BasicAuth = platform.MiddlewareBasicAuth, &platform.BasicAuth{Username: user, Password: password}
			case len(prefixes) > 0:
				in.Type, in.StripPrefix = platform.MiddlewareStripPrefix, &platform.StripPrefix{Prefixes: prefixes}
			case scheme != "":
				in.Type, in.RedirectScheme = platform.MiddlewareRedirectScheme, &platform.RedirectScheme{Scheme: scheme, Permanent: permanent}
			case cmd.Flags().Changed("allow-ip"):
				for _, text := range ranges {
					if strings.TrimSpace(text) == "" {
						return usagef("--allow-ip needs an address or a range")
					}
				}
				if len(ranges) == 0 {
					return usagef("--allow-ip needs an address or a range")
				}
				in.Type, in.IPAllowList = platform.MiddlewareIPAllowList, &platform.IPAllowList{SourceRanges: ranges}
			case cmd.Flags().Changed("rate-limit"):
				in.Type, in.RateLimit = platform.MiddlewareRateLimit, &limit
			case compress:
				in.Type = platform.MiddlewareCompress
				if cmd.Flags().Changed("compress-min-bytes") {
					in.Compress = &platform.Compress{MinResponseBodyBytes: &minBytes}
				}
			case changed(cmd, headerFlagNames...):
				settings, err := headers.headers(cmd)
				if err != nil {
					return err
				}
				in.Type, in.Headers = platform.MiddlewareHeaders, settings
			default:
				if replacement == "" {
					return usagef("--redirect-regex needs --replacement")
				}
				in.Type, in.RedirectRegex = platform.MiddlewareRedirectRegex, &platform.RedirectRegex{Regex: regex, Replacement: replacement, Permanent: permanent}
			}
			m, err := client.CreateMiddleware(cmd.Context(), in)
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: m, Columns: middlewareColumns, Rows: [][]string{middlewareRow(*m)}})
		}),
	}
	create.Flags().StringVar(&user, "basic-auth-user", "", "ask for this user name; the password comes from standard input")
	create.Flags().StringSliceVar(&prefixes, "strip-prefix", nil, "path prefix to remove (repeatable)")
	create.Flags().StringVar(&scheme, "redirect-scheme", "", "scheme to redirect to, usually https")
	create.Flags().StringVar(&regex, "redirect-regex", "", "redirect URLs that match this expression")
	create.Flags().StringVar(&replacement, "replacement", "", "with --redirect-regex: where to redirect to")
	create.Flags().BoolVar(&permanent, "permanent", false, "with a redirect: answer 301 instead of 302")
	create.Flags().StringSliceVar(&ranges, "allow-ip", nil, "address or range to let through, e.g. 198.51.100.0/24 (repeatable)")
	create.Flags().IntVar(&limit.Average, "rate-limit", 0, "requests one address may make in a period")
	create.Flags().IntVar(&limit.PeriodSeconds, "period", 0, "with --rate-limit: length of the period in seconds, 1 to 3600 (default 1)")
	create.Flags().IntVar(&limit.Burst, "burst", 0, "with --rate-limit: requests that may come at once (default: as many as --rate-limit)")
	create.Flags().BoolVar(&compress, "compress", false, "compress answers for browsers that accept it")
	create.Flags().IntVar(&minBytes, "compress-min-bytes", 0, "with --compress: send smaller answers as they are (default: the platform's)")
	headers.register(create)
	cmd.AddCommand(create)

	cmd.AddCommand(a.deleteCommand("delete <middleware>", "Delete a middleware",
		"Delete middleware %s?", "Deleted middleware %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			return client.DeleteMiddleware(cmd.Context(), args[0])
		})))
	return cmd
}
