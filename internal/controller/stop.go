// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import "context"

// leave ends every part once nobody needs it any more, and stops no container. It takes half a minute
// at the most when GitHub, the engine or the state does not answer: twenty seconds for GitHub to close the
// sessions, five for what the pool has still to write, and five for the last word of admission. A disk that
// hangs holds it until the watch ends the program. After the end of ctx each step ends at once and tells
// nobody anything, as a kill does.
func (c *controller) leave(ctx context.Context) {
	// No runner starts from here on, and what still says yes opens nothing.
	c.admission.Leave()
	// Whoever keeps the sets serves none any more, so each session that is open now is closed next.
	c.outside.end()
	c.outside.running.Wait()
	c.servings.Leave(ctx)
	// What the listeners heard last is in the store, and the pool leaves the runners as they are.
	close(c.halt)
	<-c.pooled
	c.inside.end()
	c.inside.running.Wait()
	// The loop of admission may have ended before it wrote that the controller stops.
	if err := c.admission.keep(ctx); ctx.Err() == nil {
		c.admission.refused.tell(c.Log, "that this controller stops", err)
	}
}
