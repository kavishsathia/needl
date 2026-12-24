// Starts `needl lsp` for every file and notebook. There is no logic here: what you see comes from the server.
const vscode = require("vscode");
const { LanguageClient } = require("vscode-languageclient/node");

let client;

async function start() {
  const command = vscode.workspace.getConfiguration("needl").get("path") || "needl";
  client = new LanguageClient(
    "needl",
    "needl",
    { command, args: ["lsp"] },
    {
      documentSelector: [{ scheme: "file" }, { scheme: "vscode-notebook-cell" }],
      // The links in a note run needl's own commands, and only those.
      markdown: { isTrusted: true },
    },
  );
  await client.start();
}

exports.activate = async (context) => {
  context.subscriptions.push(
    vscode.commands.registerCommand("needl.restart", async () => {
      await client?.stop().catch(() => {});
      await start();
    }),
  );
  await start();
};

exports.deactivate = () => client?.stop();
