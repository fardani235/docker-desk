# Spec Delta

## MODIFIED Requirements

### Requirement: Tags are paged by the registry's link and held up to a cap
The desk SHALL list tags with `GET /v2/<path>/tags/list?n=100`, SHALL ask for the next page only
when the operator presses `Tab`, and SHALL follow only the page the registry's `Link` names on
the same host and path. It SHALL hold at most 1000 tags and SHALL say when the registry has
more. The browser view itself SHALL NOT search or read `_catalog`; a separate search capability
MAY, under its own limits. Nothing here SHALL contact `hub.docker.com`.

#### Scenario: The next page
- **WHEN** the registry answers with a `Link` to `?n=100&last=t099` and the operator presses `Tab`
- **THEN** exactly that page is asked for and its tags are added

#### Scenario: A link elsewhere
- **WHEN** the registry's `Link` names another host
- **THEN** it is not followed and the view says so

#### Scenario: The cap
- **WHEN** 1000 tags are held and the registry names another page
- **THEN** no further page is asked for and the view says the registry has more

#### Scenario: Search is a separate capability
- **WHEN** the operator asks for a cross-repository search
- **THEN** the browser view sends no `_catalog` request, and the search capability governs that request
