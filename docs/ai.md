# Let an AI use the phones

Claude, ChatGPT and other AI apps can start your phones, look at their screens,
tap, type, and make and run scripts. They use
[MCP](https://modelcontextprotocol.io), a common way for AI apps to use tools.

An AI can't see the passwords: `type_login` types them on the phone. It can
switch phones off, but not delete them, and it can't change the setup.
What an AI reads on a screen does go to the company that runs the AI, so use
test accounts and test data.

The **Connect AI** tab shows the exact commands for your Mac, ready to copy.
Phonecrew doesn't have to be open: the AI app starts it in the background.

## Claude and Codex

These run on your Mac, so one step is enough:

- **Claude Code** and **Codex:** run the command from the page in Terminal.
- **Claude desktop app:** open **Settings, Developer, Edit Config**, add the
  text from the page, and restart Claude.

Then ask, for example: *"Start the guards, sign all of them in and clock in.
Then check that the supervisor sees six open shifts."*

## ChatGPT

ChatGPT runs on OpenAI's computers and can't reach your Mac by itself. OpenAI's
[Secure MCP Tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels)
connects the two without opening your Mac to the internet.

> These steps come from OpenAI's guide and have not been tried with phonecrew.
> The guide doesn't say which ChatGPT plans allow it, so check that yours lets
> you add a custom MCP server before you start.

1. In OpenAI's [tunnel settings](https://platform.openai.com/settings/organization/tunnels),
   create a tunnel that includes your ChatGPT workspace, and download
   `tunnel-client` for Mac.
2. In Terminal, with your own tunnel id, and the command from the
   **Connect AI** tab between the quotes of the last line:
   ```sh
   export CONTROL_PLANE_API_KEY="your runtime key"
   tunnel-client init --sample sample_mcp_stdio_local --profile phonecrew \
     --tunnel-id tunnel_your_id \
     --mcp-command "the command from the Connect AI tab"
   tunnel-client doctor --profile phonecrew --explain
   tunnel-client run --profile phonecrew
   ```
   Leave the last command running while you use it.
3. In [ChatGPT's plugin page](https://chatgpt.com/plugins) press **+**, then
   **Add custom MCP server**. Under **Connection** choose **Tunnel**, and pick
   yours.

## What the AI can do

| Tool | What it does |
| --- | --- |
| `list_phones` | who is who, and which phones are on, off or asleep. A phone that is asleep wakes when it is used |
| `start_phones`, `stop_phones` | switch some or all phones on or off |
| `see_screen`, `read_screen` | a picture of a screen, or its texts and buttons |
| `tap`, `swipe`, `press`, `type_text` | use a phone |
| `type_login` | type the phone's own username or password |
| `read_script`, `save_script`, `run_script` | make and play scripts |
| `get_progress`, `cancel_work` | follow the work that was started last, or stop all work |
