# Quick Start

Get Ekken up and running and build your first workflow in a few minutes.

## What You Need

- A computer running Windows, macOS, or Linux
- **Google Chrome** (other browsers are not supported yet)

No account, no cloud, no extra software.

## 1. Installation

1. Go to [GitHub Releases](https://github.com/hengkysteen/ekken/releases), scroll to **Assets**, and download the file for your computer:
   - **macOS Apple Silicon** (M1, M2, M3, or M4): **`ekken-mac-silicon`**
   - **macOS Intel**: **`ekken-mac-intel`**
   - **Linux**: **`ekken-linux`**
   - **Windows**: **`ekken-windows.exe`**

2. Run it:
   - **macOS Apple Silicon** — open **Terminal** and run:

     ```bash
     cd ~/Downloads
     chmod +x ekken-mac-silicon
     ./ekken-mac-silicon
     ```

   - **macOS Intel** — open **Terminal** and run:

     ```bash
     cd ~/Downloads
     chmod +x ekken-mac-intel
     ./ekken-mac-intel
     ```

     > For both Mac versions, downloaded binaries usually don't have permission to run yet, so `chmod +x` is required before opening them for the first time. If macOS says the file can't be opened because it's from an unidentified developer, go to **System Settings → Privacy & Security**, scroll down, and click **Open Anyway**.

   - **Linux** — open a terminal and run:

     ```bash
     cd ~/Downloads
     chmod +x ekken-linux
     ./ekken-linux
     ```

     > Downloaded binaries usually don't have permission to run yet, so `chmod +x` is required before opening them for the first time.

   - **Windows** — double-click the downloaded file. No `chmod` needed. If SmartScreen appears, click **More info → Run anyway**.

3. Open `http://localhost:11245` in your browser.

  ![Ekken workflow editor](assets/empty-wf-tab.png)


## 2. Create Your First Workflow

Build a simple workflow that runs manually and writes `hello ekken :)` to a text file.

![Demo of creating and running a workflow that writes a text file](assets/first-workflow.webp)

[Download the original MP4](assets/first-workflow-720p.mp4)

1. Click **`+ Create`**, enter a workflow name (for example, `hello ekken`), and click **`Create`**.

2. On the empty canvas, click **`+ Add Trigger`** and select **Timer**.
   - Its default action is already **Manual**, so the workflow only runs when you click **`Run`**.

3. Click the green **`+`** button on the right edge of the **Timer** node, search for `fs`, and select **File System**.
   - Its default action is already **Write**.
   - You can also drag nodes directly from the **Nodes** tab in the right sidebar onto the canvas (and connect them manually).

4. Open the **File System** node menu and click **`Configure`**:
   - **Output path**: click the folder icon to choose a folder, then append a file name (for example, `/myfile.txt`).
   - **Encoding**: leave it as **`Text`**.
   - **Content to write**: enter `hello ekken :)`.
   - Click **`Save Configure`**.

5. Click **`Run`**.

6. Click **`Logs`** to check the execution result. You can expand the `[DEBUG]` entry to see the output file path saved to the response variable.

7. Open the created file on your computer — it should contain `hello ekken :)`.
