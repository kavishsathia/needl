# Security

If you find a way in which needl could harm the people who use it, please report it
privately: [open a report on
GitHub](https://github.com/kavishsathia/needl/security/advisories/new). Only you and
the maintainer can see it. Please don't open a public issue for it.

Say what you did, what happened, and which version you have (`needl version`). You will
hear back in the report, and it will name you when it is published, if you want that.

Fixes go into the newest version.

## Worth knowing

- Notes come from everybody who can push to your repository. needl shows them as text
  and never runs what is in them. A coding agent reads them too, so review notes from
  strangers as you would review their code.
- `needl sync` sends notes to your git remote. Whoever can read the repository can read
  the notes, so they are no place for passwords or for data about patients.
- needl uses the network for nothing else.
