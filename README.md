# Tether

**Tether** (`tether`) connects **Google Gemini** (on the web, desktop app, or your phone) directly to your own **Mac** or **Windows PC** over your private **Tailscale** network.

> 한국어 가이드: [`README.ko.md`](README.ko.md)

## When Is Tether Useful?

Normally, Gemini runs in the cloud and cannot see the folders on your computer or run programs for you — especially when you are away from your desk using a browser or your phone. Tether bridges that gap safely:

- **Work with files on your computer from anywhere:** Ask Gemini on your phone, tablet, or laptop to find, read, summarize, or edit documents and project files inside specific folders on your Mac or Windows PC.
- **Run tasks directly on your computer:** Have Gemini run commands, check project status, or organize files directly on your machine instead of inside a restricted cloud environment.
- **Check on local AI sessions:** If you use **Herdr Desktop** on your computer, Gemini can check progress or send follow-up instructions to background sessions without interrupting what is on your screen.
- **Locked down by default:** Gemini can **only** access the folders you explicitly choose during setup. Login stays completely closed at all times except during a 10-minute window that you open yourself, protected by your own pairing password.

## What You Need Before Starting

1. **A Mac or Windows PC:**
   - **macOS** on Apple Silicon (`M1` / `M2` / `M3` / `M4`)
   - **Windows 10 or 11** (`ARM64` or `64-bit x64` — works natively, no WSL required)
2. **Tailscale installed and signed in on that computer:**
   - Enable **MagicDNS** and **Funnel** in your Tailscale account settings so Tailscale gives your computer a private HTTPS address that Gemini can reach securely (no router port-forwarding needed).
3. **A paid Google Gemini account:**
   - Needed to add **`+ Custom`** Connected Apps in Gemini Settings.

*(Optional: Install **Herdr Desktop** if you want Gemini to interact with background coding terminals on your computer.)*

## Step 1. Install Tether

Download the latest release archive for your operating system (`tether-v<version>-darwin-arm64.tar.gz` for Mac, or `tether-v<version>-windows-amd64.zip` / `tether-v<version>-windows-arm64.zip` for Windows), extract it, and place `tether` in a folder on your `PATH`.

**macOS (open Terminal):**

```bash
mkdir -p ~/.local/bin
tar -xzf tether-v0.1.1-darwin-arm64.tar.gz
install -m 0755 tether-v0.1.1-darwin-arm64/tether ~/.local/bin/tether
export PATH="$HOME/.local/bin:$PATH"
tether version
```

**Windows (open PowerShell):**

```powershell
New-Item -ItemType Directory -Force "$env:USERPROFILE\.local\bin" | Out-Null
Expand-Archive -Force .\tether-v0.1.1-windows-amd64.zip -DestinationPath .\tether-extract
Copy-Item -Force .\tether-extract\tether-v0.1.1-windows-amd64\tether.exe "$env:USERPROFILE\.local\bin\tether.exe"
$env:PATH = "$env:USERPROFILE\.local\bin;$env:PATH"
tether.exe version
```

*(On Windows ARM64 devices, use `tether-v0.1.1-windows-arm64.zip` instead.)*

## Step 2. Run First-Time Setup (`tether init`)

In your Terminal (Mac) or PowerShell (Windows), run:

```bash
tether init
```

`tether init` asks four short questions and turns everything on for you:

1. **`[1/4]` Workspace Roots (folders Gemini is allowed to access):**
   - Type the folder path you want to share — for example `~/Documents/Work` on Mac or `C:\Users\YourName\Work` on Windows. Press **`Tab`** anytime to autocomplete folder names.
   - You can add more folders one by one, then leave the line blank and press **`Enter`** when done.
   - *Safety note:* Tether will not allow sharing your entire home folder or whole drive (so private system and key folders stay protected). Pick specific work or document folders instead.
2. **`[2/4]` Tailscale Funnel Port & HTTPS URL:**
   - Tether automatically detects your Tailscale address and suggests an open port (usually **`8443`**). Press **`Enter`** twice to accept the defaults.
3. **`[3/4]` Optional Plugin Root:**
   - Type **`-`** and press **`Enter`** to skip (or simply press **`Enter`** if empty).
4. **`[4/4]` OAuth Pairing Password:**
   - Create a password (**at least 12 characters**, including an uppercase letter, lowercase letter, number, and symbol) and type it once more to confirm.
   - **Remember this password** — you will enter it in your web browser in Step 3.

Finally, press **`Enter`** (`Y`) to save your settings and allow Tether to start automatically whenever you log in to your computer.

**Keep your terminal window open!** The last line printed by `tether init` shows your personal server URL ending in **`/mcp`** (`<your-tailscale-funnel-origin-on-8443>/mcp`). You will paste that URL into Gemini in Step 3.

## Step 3. Connect Gemini (Follow This Exact Order)

> **Important — Order and Timing Matter!**
> 1. **Do NOT click Next / Connect in Gemini yet** until you run the two `tether oauth` commands in your terminal below.
> 2. Once you run `tether oauth pair`, Tether opens its password page for **10 minutes only**. Finish clicking Connect in Gemini within those 10 minutes.

### 3-1. Open the Custom App Form in Gemini (and Pause)

1. Open **Google Gemini** in your browser and go to **Settings → Connected Apps**.
2. Click **`+ Custom`**.
3. In the **Server URL** field, paste `<your-tailscale-funnel-origin-on-8443>/mcp` printed at the end of `tether init`.
4. Expand **Additional settings** and **copy the Redirect URI** generated by Google.
5. **STOP HERE — leave this Gemini popup open on screen, and do NOT click Next or Connect yet.**

### 3-2. Run Two Commands in Your Computer's Terminal

Switch to your Terminal / PowerShell window and run these two commands **in order**:

1. **Give Tether the Redirect URI you just copied** (this prints your `Client ID` and `Client Secret`):
   ```bash
   tether oauth init-client --redirect-uri "<paste-copied-redirect-uri>"
   ```
2. **Tell Tether to listen for your password for the next 10 minutes:**
   ```bash
   tether oauth pair
   ```

### 3-3. Finish Connecting in Gemini (Within 10 Minutes)

1. Copy the **`Client ID`** and **`Client Secret`** shown in your terminal and paste them into the open Gemini popup.
2. **Now** click **Next / Connect** in Gemini.
3. A browser window opens asking for your **Tether pairing password** (the password you created in Step 2).
4. Enter your password and approve. Your computer is now connected to Gemini!

### What If Something Goes Wrong During Pairing?

- **You see a `403` or "Pairing window closed" message:** Either you clicked Connect in Gemini before running `tether oauth pair`, or more than **10 minutes** passed after running `tether oauth pair`. Simply run `tether oauth pair` again in your terminal to open a fresh 10-minute window, then click Connect in Gemini right away.
- **Forgot your pairing password:** Run `tether oauth set-password` in your terminal to set a new password anytime (no restart needed), then run `tether oauth pair`.

## Step 4. How to Use Tether in Gemini

No extra plugins, skills, or special commands are needed — Tether's tools activate automatically once connected.

1. Open a Gemini chat (on the web, desktop app, or mobile app) and check that **Tether** is switched on in the chat's **Tools (`+`)** menu.
2. Start the **first message** of a new chat with **`Tether: `** (followed by a space) so Gemini knows immediately to work with your computer:
   - `"Tether: Show me which folders are available on my computer."`
   - `"Tether: Read the meeting notes in my work folder and summarize the action items."`
   - `"Tether: Create a clean checklist file inside my project folder."`
3. Once Tether responds on the first turn of a chat, you can continue chatting naturally without repeating `Tether: ` on every reply.

*(Tip for macOS Gemini Desktop App users: Simple file edits inside folders you connected directly to the desktop app work without Tether. Start your prompt with `Tether: ` whenever you use Gemini on Windows, Web, or Mobile, or whenever you want Gemini to run tasks on your computer.)*

## Everyday Management

Run any of these commands in Terminal (Mac) or PowerShell (Windows) whenever you want to adjust or check Tether:

| What you want to do | Command |
| --- | --- |
| Add or change shared folders or port settings | `tether init` |
| Check whether Tether is healthy and running | `tether doctor` |
| Change your OAuth pairing password | `tether oauth set-password` |
| Immediately disconnect Gemini (revoke access) | `tether oauth revoke` |
| Restart the background Tether service | `tether daemon restart` |
| Stop Tether completely and remove login auto-start | `tether daemon uninstall --funnel-off` |

## Maintainer & Advanced Documentation

For building from source, running automated tests, full CLI/configuration specifications, troubleshooting runbooks, and advanced multi-agent ecosystem integration, see [`docs/README.md`](docs/README.md) and [`TESTING.md`](TESTING.md).

## License

[MIT License](LICENSE) — Copyright (c) 2026 Root Kernel.
