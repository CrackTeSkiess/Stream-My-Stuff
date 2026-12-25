import { Player } from './player.svelte'

/** Le lecteur unique de la page. */
export const player = new Player(new Audio())
