# WordPress Go

[![Project co-author: Imran](docs/co-author.svg)](#credits)

WordPress Go is a standalone publishing CMS written in Go. It includes a WordPress-style admin dashboard and block editor, a public website, and WordPress XML migration tools. Templates, CSS, and browser scripts are embedded in one executable. The application uses the Go standard library and stores its data locally.

## Contents

- [Quick start](#quick-start)
- [Feature overview](#feature-overview)
- [Publishing workflow](#publishing-workflow)
- [Categories and tags](#categories-and-tags)
- [Images and galleries](#images-and-galleries)
- [Comments and roles](#comments-and-roles)
- [Site settings and public routes](#site-settings-and-public-routes)
- [Read-only API](#read-only-api)
- [WordPress import and export](#wordpress-import-and-export)
- [Configuration and deployment](#configuration-and-deployment)
- [Backup and restore](#backup-and-restore)
- [Development and testing](#development-and-testing)
- [Troubleshooting](#troubleshooting)
- [Credits](#credits)

## Quick start

On Windows, run the executable from the project directory if it has already been built.

```powershell
.\bin\wordpress-go.exe
```

To run from source on Windows, macOS, or Linux, use Go 1.25 or later.

```sh
go run .
```

1. Open [Setup](http://127.0.0.1:8080/setup).
2. Enter a site name, an optional tagline, and the first administrator's credentials. A username uses 3–40 lowercase letters, digits, dots, underscores, or hyphens and starts with a letter or digit. The password must be at least 12 characters.
3. Open the [Dashboard](http://127.0.0.1:8080/admin). Choose **New post** to start writing or **Settings** to configure the site.
4. Open the [public homepage](http://127.0.0.1:8080/) to view published content. On later visits, sign in at [/login](http://127.0.0.1:8080/login).

## Feature overview

| Area | Features |
| --- | --- |
| Administration | Dashboard totals, recent activity, searchable post and page lists, status filters, and mobile navigation |
| Editing | Full-screen editor, searchable block inserter, document settings, word count, and Markdown source mode |
| Publishing | Posts and pages, drafts, saved preview, publishing, UTC scheduling, revision restore, and recoverable trash |
| Organization | Category checkboxes, inline category creation, parent and child categories, custom category URLs, tags, and archive pages |
| Media | Visual image picker, uploads from the editor or Media Library, image blocks, featured images, ordered galleries, and alternative text |
| Readers | Three built-in themes, static or posts homepage, menus, search, paginated archives, comments, RSS, and sitemap |
| Accounts | Administrator, editor, and author roles, profile editing, password changes, and session-based sign-in |
| Transfer | WordPress WXR import and export for posts and pages, plus a read-only JSON API for published content |

## Publishing workflow

1. Open [Posts](http://127.0.0.1:8080/admin/content/post) or [Pages](http://127.0.0.1:8080/admin/content/page) and create an entry.
2. Enter a title. Use **+** in the toolbar or type `/` in an empty paragraph to open the block inserter. Available blocks include **Paragraph**, **Heading**, **List**, **Quote**, **Image**, and **Gallery**.
3. Select a block to access its move and remove controls. A paragraph also offers bold and link insertion. Use **Edit Markdown** at the bottom of the editor to work directly with the source. Return to **Visual editor** to edit as blocks.
4. Open the right-hand document settings to add an excerpt, choose a URL slug, assign categories and tags, manage comments, or choose a featured image. On a narrow screen, open the settings with the top-right settings button.
5. Choose **Save draft** or **Publish**. Save once to enable **Preview**, which opens the saved version. To schedule a post or page, choose **Scheduled**, set a future publication date in **UTC**, and select **Schedule**. The entry becomes public when a request arrives at or after that time.
6. To revisit earlier content, open **Revisions** on a saved entry and select a version. The editor retains up to 30 earlier revisions. Use the **Trash** status filter on the post or page list to find and restore trashed entries.

Published posts use `/post/{slug}` and published pages use `/page/{slug}`. Leaving the slug blank generates it from the title. Duplicate slugs are disambiguated within the same content type.

## Categories and tags

### Create or assign a category in the editor

1. In the post editor, open **Categories** in the document settings.
2. Check any categories to assign them to the current post.
3. To create a category, select **Add new category**, enter a name, and optionally choose a parent.
4. Select **Add new category** again to create it. The new category is checked in the current editor. Save or publish the post to persist the assignment.

### Manage categories

Administrators and editors can open [Posts → Categories](http://127.0.0.1:8080/admin/categories) to create a category with a name, slug, parent, and description. Select an existing category's name to edit it. Authors can assign existing categories to their own posts.

Category archives are available at `/category/{slug}`. A parent archive includes posts assigned to its descendants. Existing category names from earlier WordPress Go versions are recognized by the category manager. Add tags as comma-separated names in **Tags**. Each tag has its own archive at `/tag/{slug}`.

## Images and galleries

The Media Library accepts JPEG, PNG, GIF, and WebP files up to 10 MiB per image. Upload at [Media](http://127.0.0.1:8080/admin/media) or from the editor's visual picker. The picker displays thumbnails and supports filename search.

| What you want | Where to do it |
| --- | --- |
| Add a cover to a post or page | Open document settings → **Featured image** → **Set featured image**. Upload or choose an image, confirm the selection, and add alternative text. The cover appears on the article and on its public listing card. Replace or remove it from the same panel. |
| Insert one image into the body | Choose **+ → Image**. Pick an image from the Media Library or enter a local media path or HTTPS URL. Add alternative text for the image in that block. |
| Insert a gallery into the body | Choose **+ → Gallery → Add images**. Select multiple thumbnails or upload files, then confirm. Use the arrow controls to change image order and the remove control to remove individual images. Each image can have its own alternative text. |
| Copy an image into Markdown | Open **Media** and copy the image snippet. Paste it into **Edit Markdown**. |

Media Library uploads are saved immediately. The featured image, galleries, and other content settings are applied when you save or publish the entry. Removing an image from a gallery leaves the file in the library. Deleting a file from the Media Library removes it from the site and can break links to that file in article bodies or galleries.

## Comments and roles

Allow comments site-wide in **Settings**, then enable them on individual posts or pages under **Discussion**. New comments enter moderation. Administrators and editors can approve them, return them to pending, mark them as spam, or delete them from [Comments](http://127.0.0.1:8080/admin/comments).

| Role | Permissions |
| --- | --- |
| Administrator | Manage all posts, pages, categories, comments, media, site settings, users, and WordPress import/export |
| Editor | Manage all posts and pages, categories, comments, and media |
| Author | Create and manage their own posts, assign existing categories, and upload media |

Administrators create accounts and change roles under [Users](http://127.0.0.1:8080/admin/users). Each user can change their display name and password under [Profile](http://127.0.0.1:8080/admin/profile).

## Site settings and public routes

Under [Settings](http://127.0.0.1:8080/admin/settings), administrators can set the site title, tagline, public URL, homepage, theme, and site-wide comment setting. The built-in themes are **Linen**, **Ink**, and **Garden**. Choose **Latest posts** for the homepage or select a published page. To add a published page to the public menu, enable **Show in site navigation** in that page's **Navigation** settings.

| Route | Purpose |
| --- | --- |
| `/` | Configured homepage |
| `/blog` | Latest posts |
| `/blog?q=search+term` | Search published posts and pages |
| `/post/{slug}`, `/page/{slug}` | Public content |
| `/category/{slug}`, `/tag/{slug}` | Category and tag archives |
| `/feed.xml` | RSS feed for recent public posts |
| `/sitemap.xml` | Sitemap for published posts and pages |
| `/admin`, `/wp-admin/` | Administration dashboard and its WordPress-style shortcut |

## Read-only API

Published posts and pages are available without signing in. Due scheduled items are included once they become public. Individual requests for unavailable content return HTTP 404.

| Method and route | Response |
| --- | --- |
| `GET /wp-json/wp/v2/posts` | Published post collection |
| `GET /wp-json/wp/v2/posts/{id}` | One published post by numeric ID |
| `GET /wp-json/wp/v2/pages` | Published page collection |
| `GET /wp-json/wp/v2/pages/{id}` | One published page by numeric ID |

Collections support `search`, exact `slug`, `page`, and `per_page`. The default page size is 10 and the maximum is 100. Collection responses include the `X-WP-Total` and `X-WP-TotalPages` headers. Entries include ID, slug, type, status, link, publication and modification times in UTC, rendered title, rendered body and excerpt, author ID, and featured media ID. A featured media ID of `0` means no cover is set.

```powershell
Invoke-RestMethod 'http://127.0.0.1:8080/wp-json/wp/v2/posts?search=travel&per_page=5'
```

## WordPress import and export

1. In WordPress, export your content as a WordPress eXtended RSS (WXR) XML file.
2. In WordPress Go, open [Import / Export](http://127.0.0.1:8080/admin/tools), choose the file, and select **Import content**.
3. Review the imported entries in **Posts** and **Pages**, then publish when ready. By default, imports are drafts. You can opt into preserving supported published and future-scheduled statuses.

Import supports posts, pages, category names, and tag names. Imported entries are assigned to the administrator doing the import. Original WordPress HTML is converted to readable text. Repeat imports skip items with the same source identifier. The request limit for WXR uploads is 20 MiB, including multipart overhead.

Use **Download XML** on the same screen to export posts and pages with their category and tag names. Trash is omitted. WordPress Go's own XML can preserve its Markdown source, including gallery markup. Gallery images and other media files need to be carried over as part of a data-directory backup if you need them on another WordPress Go instance.

### Compatibility scope

WordPress Go implements a subset of WordPress publishing workflows. Its block editor supports the blocks listed above. Full Gutenberg block-layout migration, PHP plugins and themes, multisite, complete REST API compatibility, and WXR migration of user accounts, comments, and media attachments are outside the current feature set. Use a data-directory backup for full WordPress Go recovery.

## Configuration and deployment

| Flag or environment variable | Default | Purpose |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | HTTP listen address |
| `-data` | `data` | Database and media directory, relative to the working directory unless absolute |
| `-secure-cookies` | Off | Require HTTPS for the session and form cookies |
| `WORDPRESS_GO_SETUP_KEY` | Unset | Protect initial setup. Required for first start on a non-loopback address. |

The default address is local to your computer. You can choose a different port or run a separate local test site with its own data directory.

```powershell
.\bin\wordpress-go.exe -addr 127.0.0.1:8081 -data data-test
```

For a public site, run the application behind an HTTPS reverse proxy and preserve the public `Host` header. Set `WORDPRESS_GO_SETUP_KEY` in the server environment before exposing initial setup, and run with `-secure-cookies`. Enter the site's full public URL in **Settings** so API responses, the sitemap, RSS, and exports use the public address.

The app hashes passwords with salted PBKDF2, stores hashed session tokens, and validates form submissions. Use one application process per data directory. The JSON store replaces the database file on each change and is intended for small sites.

## Backup and restore

- The data directory contains `site.json` for content, accounts, categories, settings, and records, plus `media/` for uploaded files.
- Stop the server before copying the entire directory. Keep the backup private because it contains account records and private content.
- To restore, stop the server, copy the backup to a separate directory, then start the app with `-data` pointing to that restored directory. Confirm that login, published content, and images work.
- Use a WXR export when you need a portable content file. Use the data directory when you need the complete site.

## Development and testing

Build the Windows executable from the project directory.

```powershell
New-Item -ItemType Directory -Force bin | Out-Null
go build -trimpath -o bin/wordpress-go.exe .
```

On macOS or Linux, create the output directory and build the executable.

```sh
mkdir -p bin
go build -trimpath -o bin/wordpress-go .
```

Run the automated checks.

```sh
go test ./...
go vet ./...
```

| Path | Responsibility |
| --- | --- |
| `main.go` | Application setup, routes, HTML rendering, and embedded static assets |
| `store.go` | Data types and persistence |
| `auth.go` | Setup, sign-in, sessions, and form validation |
| `content.go` | Posts, pages, scheduling, revisions, search, and content rendering |
| `categories.go` | Category management, hierarchy, and editor assignments |
| `admin.go` | Dashboard, settings, users, profile, comments, and media |
| `syndication.go` | RSS, sitemap, JSON API, and WordPress XML transfer |
| `templates/` and `static/` | HTML views, styles, editor behavior, and the visual media picker |
| `app_test.go` | HTTP workflow and scheduling tests |

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Port 8080 is already in use | Run with `-addr 127.0.0.1:8081` and open port 8081 in your browser. |
| Setup appears again | Verify the server's working directory and the configured `-data` directory. |
| The publish controls or picker are missing | Refresh the current page and check that browser JavaScript is enabled. Restart the application after rebuilding because it embeds its assets. |
| A scheduled post has not appeared | Check that the entry is saved as **Scheduled** and its configured time has passed in UTC. |
| An image disappeared after a restore | Verify that the restored `media/` directory came from the same backup as `site.json`. |
| Login does not stick behind a proxy | Verify that the public URL uses HTTPS and the reverse proxy forwards the original host. For local HTTP development, leave `-secure-cookies` off. |

## Credits

**Imran** is credited as a project co-author. The planned GitHub publishing account is [@aeoexpert](https://github.com/aeoexpert).

## References

- [Install Go](https://go.dev/doc/install)
- [WordPress post settings](https://wordpress.org/documentation/article/page-post-settings-sidebar/)
- [WordPress category management](https://wordpress.org/documentation/article/posts-categories-screen/)
- [WordPress gallery block](https://wordpress.org/documentation/article/gallery-block/)
- [WordPress WXR export](https://developer.wordpress.org/cli/commands/export/)
- [WordPress REST API reference](https://developer.wordpress.org/rest-api/reference/)
