## For admins

- **No false firewall warning after the server restarts**: Collie could say that it couldn't confirm the firewall that keeps agents off your network, and notify you, although nothing was wrong: the server's network wasn't ready yet. It now waits until it is, and warns you if the resolver for containers is still missing 10 minutes after the start. Any other problem with the firewall is still reported at once.
