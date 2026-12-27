# Let an AI use the phones

Claude, ChatGPT and other AI apps can start your phones, look at their screens,
tap, type, make and run scripts, and read what went wrong. They use
[MCP](https://modelcontextprotocol.io), a common way for AI apps to use tools.

An AI can't see the passwords: `type_login` types them on the phone. It can
switch phones off, but not delete them, and it can't change the setup.
What an AI reads on a screen does go to the company that runs the AI, so use
test accounts and test data.

The **Connect AI** tab shows the exact commands for your computer, ready to copy.
Phonecrew doesn't have to be open: the AI app starts it in the background.

The AI app can also run on a laptop that [controls your phones](computers.md): take the
command from the **Connect AI** tab there.

## Claude and Codex

These run on your computer, so one step is enough:

- **Claude Code** and **Codex:** run the command from the page in Terminal.
- **Claude desktop app:** open **Settings, Developer, Edit Config**, add the
  text from the page, and restart Claude.

Then ask, for example: *"Start the guards, sign all of them in and clock in.
Then check that the supervisor sees six open shifts."* Or: *"Run the check Explore the
app on everyone, and tell me what failed and why."*

## ChatGPT

ChatGPT runs on OpenAI's computers and can't reach your computer by itself. OpenAI's
[Secure MCP Tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels)
connects the two without opening your computer to the internet.

> These steps come from OpenAI's guide and have not been tried with phonecrew.
> The guide doesn't say which ChatGPT plans allow it, so check that yours lets
> you add a custom MCP server before you start.

1. In OpenAI's [tunnel settings](https://platform.openai.com/settings/organization/tunnels),
   create a tunnel that includes your ChatGPT workspace, and download
   `tunnel-client` for your computer.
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
| `list_phones` | who is who, which phones are on, off or asleep, and the scripts and routines. A phone that is asleep wakes when it is used |
| `start_phones`, `stop_phones` | switch some or all phones on or off |
| `see_screen`, `read_screen` | a picture of a screen, or its texts and buttons |
| `wait_for` | wait until a text comes up on a screen |
| `tap`, `swipe`, `press`, `type_text` | use a phone |
| `type_login` | type the phone's own username or password |
| `open_app` | open the app, or start it anew |
| `open_link` | open a web address or a link of your app |
| `read_script`, `save_script` | make scripts |
| `run_script` | play a script, a ready-made check or a routine, and tell how it went on each phone |
| `get_result` | what each phone did in a run, step by step, and why some failed |
| `set_network` | make the way to your backend slow, or cut it off, to see how the app copes |
| `set_place` | tell phones where they are on the map |
| `get_progress`, `cancel_work` | follow the work that was started last, or stop all work |
