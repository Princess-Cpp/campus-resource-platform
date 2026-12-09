// Loopback-only SMTP receiver for the packaged integration test. No relay.
import { createServer } from 'node:net'
import { once } from 'node:events'
import { createInterface } from 'node:readline'

export async function testMailbox() {
  const messages = []
  const listener = createServer(socket => {
    socket.on('error', () => socket.destroy())
    socket.setTimeout(8000, () => socket.destroy())
    socket.write('220 localhost ready\r\n')
    let data = null
    const lines = createInterface({input:socket, crlfDelay:Infinity})
    lines.on('line', line => {
      if (data !== null) {
        if (line !== '.') { data.push(line); return }
        messages.push(data.join('\n'))
        data = null
      } else if (line === 'DATA') {
        data = []
        socket.write('354 send message\r\n')
        return
      } else if (line === 'QUIT') {
        socket.end('221 bye\r\n')
        return
      }
      socket.write('250 OK\r\n')
    })
  })
  listener.listen(0, '127.0.0.1')
  await once(listener, 'listening')
  return { messages, address:'127.0.0.1:' + listener.address().port, close:()=>listener.close() }
}
