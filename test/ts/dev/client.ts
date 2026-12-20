import clsx from "clsx";
import { greeting } from "@test/dev_greeting";

const classes = clsx("btn", { active: true, hidden: false });
const el = document.getElementById("root");
if (el) {
  el.textContent = `${greeting()}:${classes}`;
}
console.log(`${greeting()}:${classes}`);
