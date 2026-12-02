# Spec Delta

## MODIFIED Requirements

### Requirement: The view offers a copy on a container

On a container the Files view SHALL offer copy out (`o`), copy in (`i`) and copy to another
daemon (`C`). `o` SHALL copy the marked set or the highlighted path; `i` SHALL copy in to the
highlighted path; `C` SHALL act on the highlighted path alone. The footer and help SHALL list all
three and say what `o` will copy. On an image the keys SHALL say a copy needs a container.
Opening a copy form SHALL send nothing and SHALL leave the tree as it is.

#### Scenario: The keys are offered
- **WHEN** the Files view is on a container
- **THEN** the footer and the help list copy out, copy in and copy to another daemon for the highlighted path

#### Scenario: The marked set
- **WHEN** three paths are marked on a container and `o` is pressed
- **THEN** the footer says `o` copies three marked paths, and the set form opens with those three

#### Scenario: The cross-daemon key
- **WHEN** the view is on a container with a path highlighted and `C` is pressed
- **THEN** the destination daemon chooser opens with that path captured, and nothing is sent

#### Scenario: An image
- **WHEN** the view is on an image and one of the keys is pressed
- **THEN** the desk says a copy needs a container, and no form opens

#### Scenario: Opening a form changes nothing
- **WHEN** a copy form is opened
- **THEN** no request has been sent, the tree is unchanged and no size appears for a path the view did not have one for
