import clsx from "clsx";
import { greeting } from "@test/dev_greeting";

const server = Bun.serve({
  port: 0,
  fetch() {
    const classes = clsx("btn", { active: true, hidden: false });
    return new Response(`${greeting()}:${classes}`);
  },
});

console.log(`PORT=${server.port}`);
