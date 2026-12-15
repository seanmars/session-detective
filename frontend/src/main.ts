import {createApp} from 'vue'
import App from './App.vue'
// The fonts ship with the app: it works with no network.
import '@fontsource-variable/fraunces/opsz.css'
import '@fontsource/ibm-plex-sans/400.css'
import '@fontsource/ibm-plex-sans/500.css'
import '@fontsource/ibm-plex-sans/600.css'
import './style.css'

createApp(App).mount('#app')
