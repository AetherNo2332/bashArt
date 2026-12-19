import net from "node:net";
import os from "node:os";

const addresses = Object.values(os.networkInterfaces()).flat().filter(Boolean);
const containerAddress = addresses.find((address) => address.family === "IPv4" && !address.internal)?.address;
const host = process.env.BASHART_AGENT_PRIVATE_HOST || containerAddress || "127.0.0.1";
const port = Number(process.env.BASHART_AGENT_PRIVATE_PORT || "18081");

if (!Number.isInteger(port) || port < 1 || port > 65535) process.exit(1);

const socket = net.createConnection({ host, port });
const finish = (code) => {
  socket.destroy();
  process.exit(code);
};

socket.setTimeout(1500, () => finish(1));
socket.once("connect", () => finish(0));
socket.once("error", () => finish(1));
