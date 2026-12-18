- **Variables for each paddock**: on a paddock's page, **Environment variables (this paddock)** holds `KEY=VALUE` lines for its Home and its projects' agents and terminals, such as that customer's API key. Saving asks for your passkey. In a group's paddock, each member has their own.
  - **My environment** no longer reaches inside a paddock, apart from your agents' own sign-in and model settings (such as `ANTHROPIC_API_KEY`). Projects already in a paddock that relied on other variables from it need them set on the paddock's page.
- **Less of your own setup inside paddocks**: your MCP servers, your plugins and your groups' plugins no longer come into a paddock's projects, and claude.ai's connectors and Codex's apps are off there, as they already were in its Home. Your instructions and skills still come in, and of your settings only a few, such as the model and your name and email for git. The paddock's page says what reaches in.
- **Moving a project between paddocks restarts its work**: its running agents and terminals stop, and the move says how many containers that is. They start again with only what the paddock lets in.

## For admins

- **Projects in a paddock run only in a container**: Collie refuses to move a project that runs directly on the server into a paddock, or to make one there run on the server. One already there runs nothing until it runs in a container again.
