// VibeNebulaScreen.kt — Vibe Nebula 3D Renderer (Jetpack Compose + OpenGL)
//
// Implements Requirement 7 & 8 on Android.
// Renders match particles in 3D space coloured and sized by similarity/phase.

package com.omnyxnet.comms.ui.screens

import android.content.Context
import android.opengl.GLES20
import android.opengl.GLSurfaceView
import android.opengl.Matrix
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import com.omnyxnet.comms.models.BlindDatePhase
import com.omnyxnet.comms.models.VibeMatch
import java.nio.ByteBuffer
import java.nio.ByteOrder
import javax.microedition.khronos.egl.EGLConfig
import javax.microedition.khronos.opengles.GL10
import kotlin.math.*

@Composable
fun VibeNebulaScreen(
    matches: List<VibeMatch>,
    currentPhase: BlindDatePhase,
    modifier: Modifier = Modifier
) {
    val state = remember { VibeNebulaRendererState() }
    LaunchedEffect(matches, currentPhase) {
        state.matches = matches
        state.phase   = currentPhase
    }

    AndroidView(
        factory = { ctx -> VibeNebulaGLView(ctx, state) },
        modifier = modifier.fillMaxSize()
    )
}

// ─────────────────────────────────────────────────────────────────────────────

class VibeNebulaRendererState {
    @Volatile var matches: List<VibeMatch> = emptyList()
    @Volatile var phase: BlindDatePhase    = BlindDatePhase.PHASE1_VIBE_ONLY
}

class VibeNebulaGLView(context: Context, state: VibeNebulaRendererState) : GLSurfaceView(context) {
    init {
        setEGLContextClientVersion(2)
        setRenderer(VibeNebulaRenderer(state))
        renderMode = RENDERMODE_CONTINUOUSLY
    }
}

class VibeNebulaRenderer(private val state: VibeNebulaRendererState) : GLSurfaceView.Renderer {
    private var shaderProgram = 0
    private val projMatrix = FloatArray(16)
    private val viewMatrix = FloatArray(16)
    private val mvpMatrix  = FloatArray(16)

    override fun onSurfaceCreated(gl: GL10?, config: EGLConfig?) {
        GLES20.glClearColor(0.02f, 0.02f, 0.08f, 1f)
        GLES20.glEnable(GLES20.GL_DEPTH_TEST)
        shaderProgram = buildShaderProgram()
    }

    override fun onSurfaceChanged(gl: GL10?, width: Int, height: Int) {
        GLES20.glViewport(0, 0, width, height)
        val ratio = width.toFloat() / height
        Matrix.frustumM(projMatrix, 0, -ratio, ratio, -1f, 1f, 2f, 20f)
    }

    override fun onDrawFrame(gl: GL10?) {
        GLES20.glClear(GLES20.GL_COLOR_BUFFER_BIT or GLES20.GL_DEPTH_BUFFER_BIT)
        Matrix.setLookAtM(viewMatrix, 0, 0f, 3f, 6f, 0f, 0f, 0f, 0f, 1f, 0f)

        GLES20.glUseProgram(shaderProgram)
        val mvpHandle   = GLES20.glGetUniformLocation(shaderProgram, "uMVPMatrix")
        val colorHandle = GLES20.glGetUniformLocation(shaderProgram, "uColor")
        val posHandle   = GLES20.glGetAttribLocation(shaderProgram, "aPosition")

        for (match in state.matches) {
            drawSphere(
                cx = match.positionX * 4f,
                cy = match.positionY * 2.5f,
                cz = match.positionZ * 4f,
                radius = 0.08f + match.similarity * 0.15f,
                color = particleColor(match.similarity, state.phase),
                posHandle = posHandle,
                colorHandle = colorHandle,
                mvpHandle = mvpHandle
            )
        }
    }

    private fun particleColor(similarity: Float, phase: BlindDatePhase): FloatArray = when (phase) {
        BlindDatePhase.PHASE1_VIBE_ONLY  ->
            floatArrayOf(0.3f, 0.3f, 0.4f + similarity * 0.5f, 0.85f)
        BlindDatePhase.PHASE2_VOICE_TEXT ->
            floatArrayOf(0.2f, similarity * 0.9f, 0.4f, 1.0f)
        BlindDatePhase.PHASE3_FULL_ID    ->
            if (similarity > 0.8f) floatArrayOf(1f, 0.84f, 0f, 1f)
            else floatArrayOf(0.3f, 0.5f, 1f, 1f)
    }

    private fun drawSphere(
        cx: Float, cy: Float, cz: Float,
        radius: Float,
        color: FloatArray,
        posHandle: Int, colorHandle: Int, mvpHandle: Int
    ) {
        val segments = 8
        val verts = mutableListOf<Float>()
        for (i in 0..segments) {
            val phi = PI.toFloat() * i / segments
            for (j in 0..segments) {
                val theta = 2f * PI.toFloat() * j / segments
                verts.add(cx + radius * sin(phi) * cos(theta))
                verts.add(cy + radius * cos(phi))
                verts.add(cz + radius * sin(phi) * sin(theta))
            }
        }
        val vbuf = ByteBuffer.allocateDirect(verts.size * 4).order(ByteOrder.nativeOrder())
            .asFloatBuffer().apply { put(verts.toFloatArray()); position(0) }

        val modelMatrix = FloatArray(16).also { Matrix.setIdentityM(it, 0) }
        val temp = FloatArray(16)
        Matrix.multiplyMM(temp, 0, projMatrix, 0, viewMatrix, 0)
        Matrix.multiplyMM(mvpMatrix, 0, temp, 0, modelMatrix, 0)

        GLES20.glUniformMatrix4fv(mvpHandle, 1, false, mvpMatrix, 0)
        GLES20.glUniform4fv(colorHandle, 1, color, 0)
        GLES20.glEnableVertexAttribArray(posHandle)
        GLES20.glVertexAttribPointer(posHandle, 3, GLES20.GL_FLOAT, false, 12, vbuf)
        GLES20.glDrawArrays(GLES20.GL_POINTS, 0, verts.size / 3)
        GLES20.glDisableVertexAttribArray(posHandle)
    }

    private fun buildShaderProgram(): Int {
        val vs = """
            attribute vec4 aPosition;
            uniform mat4 uMVPMatrix;
            void main() { gl_Position = uMVPMatrix * aPosition; gl_PointSize = 6.0; }
        """.trimIndent()
        val fs = """
            precision mediump float;
            uniform vec4 uColor;
            void main() { gl_FragColor = uColor; }
        """.trimIndent()
        fun compile(type: Int, src: String): Int {
            val s = GLES20.glCreateShader(type)
            GLES20.glShaderSource(s, src); GLES20.glCompileShader(s); return s
        }
        val p = GLES20.glCreateProgram()
        GLES20.glAttachShader(p, compile(GLES20.GL_VERTEX_SHADER, vs))
        GLES20.glAttachShader(p, compile(GLES20.GL_FRAGMENT_SHADER, fs))
        GLES20.glLinkProgram(p)
        return p
    }
}
